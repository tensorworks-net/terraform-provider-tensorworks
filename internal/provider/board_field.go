package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

type boardFieldResource struct{ base }

func newBoardFieldResource() resource.Resource { return &boardFieldResource{} }

type boardFieldModel struct {
	Key           types.String `tfsdk:"key"`
	ProjectID     types.String `tfsdk:"project_id"`
	BoardID       types.String `tfsdk:"board_id"`
	Kind          types.String `tfsdk:"kind"`
	Name          types.String `tfsdk:"name"`
	BeforeKey     types.String `tfsdk:"before_key"`
	Options       types.Set    `tfsdk:"options"`
	OptionIDs     types.Map    `tfsdk:"option_ids"`
	OnCard        types.Bool   `tfsdk:"on_card"`
	Due           types.Bool   `tfsdk:"due"`
	EpicProjectID types.String `tfsdk:"epic_project_id"`
	EpicBoardID   types.String `tfsdk:"epic_board_id"`
}

func (r *boardFieldResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_board_field"
}

func (r *boardFieldResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A card field of a board. The built-in kinds (`points`, `assignee`, `epic`, `links`, `files`) can each be added once and keep their values when removed; other kinds can be added any number of times and lose their values when removed.",
		Attributes: map[string]schema.Attribute{
			"key":        idAttribute("The field’s key: the kind for a built-in field, otherwise its id."),
			"project_id": projectIDAttribute(),
			"board_id":   parentAttribute("The board."),
			"kind": schema.StringAttribute{
				Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{oneOf("points", "assignee", "epic", "links", "files", "select", "text", "date", "link", "user", "tags", "number")},
				MarkdownDescription: "`points`, `assignee`, `epic`, `links`, `files`, or `select` (multiselect), `text`, `date`, `link` (a named link type such as Blocked by), `user`, `tags` or `number`.",
			},
			"name": schema.StringAttribute{Required: true, MarkdownDescription: "1–100 characters, unique on the board ignoring case."},
			"before_key": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The field it comes just before on cards (another `tensorworks_board_field`’s `key`). Fields given this way keep that order: one moved in the app is moved back. Unset to leave its place alone (new fields go after the others).",
			},
			"options": schema.SetAttribute{
				ElementType: types.StringType, Optional: true,
				MarkdownDescription: "A `select` field’s choices. Renaming one here removes the old choice (and its values on cards) and adds a new one.",
			},
			"option_ids":      schema.MapAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "Each choice’s id, by name."},
			"on_card":         optionalBool("Whether to show it on cards, not only in card details."),
			"due":             optionalBool("A `date` field only: whether it is a due date (cards count down to it and show late once past)."),
			"epic_project_id": schema.StringAttribute{Optional: true, Validators: []validator.String{hexID}, MarkdownDescription: "An `epic` field only: the project of the board whose cards are its epics."},
			"epic_board_id":   schema.StringAttribute{Optional: true, Validators: []validator.String{hexID}, MarkdownDescription: "An `epic` field only: the board whose cards are its epics."},
		},
	}
}

func (r *boardFieldResource) scope(m *boardFieldModel, more map[string]any) map[string]any {
	return client.Scope(m.ProjectID.ValueString(), m.BoardID.ValueString(), more)
}

func (r *boardFieldResource) read(ctx context.Context, m *boardFieldModel, v versions) (bool, error) {
	fields, err := r.client.ListFields(ctx, m.ProjectID.ValueString(), m.BoardID.ValueString())
	if client.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for i, f := range fields {
		if f.Key != m.Key.ValueString() {
			continue
		}
		if f.Builtin && !f.Enabled {
			return false, nil
		}
		v.keep("field", f.Version)
		// where it is among the fields cards show (a built-in one not added shows nowhere), for a field whose place is given
		if known(m.BeforeKey) {
			m.BeforeKey = types.StringNull()
			for _, next := range fields[i+1:] {
				if !next.Builtin || next.Enabled {
					m.BeforeKey = types.StringValue(next.Key)
					break
				}
			}
		}
		m.Kind = types.StringValue(f.Kind)
		m.Name = types.StringValue(f.Name)
		m.OnCard = types.BoolValue(f.OnCard)
		m.Due = types.BoolValue(f.Due != nil && *f.Due)
		names, ids := make([]string, 0, len(f.Options)), map[string]attr.Value{}
		for _, o := range f.Options {
			names = append(names, o.Name)
			ids[o.Name] = types.StringValue(o.ID)
		}
		// a field with no choices reads as options left out, so an empty set and none agree
		if len(names) > 0 {
			m.Options = setOf(names)
		} else if !m.Options.IsNull() && len(m.Options.Elements()) > 0 || m.Options.IsUnknown() {
			m.Options = types.SetNull(types.StringType)
		}
		m.OptionIDs = types.MapValueMust(types.StringType, ids)
		if f.Source != nil && *f.Source != "" {
			parts := strings.Split(*f.Source, "/")
			if len(parts) == 3 {
				m.EpicProjectID, m.EpicBoardID = types.StringValue(parts[1]), types.StringValue(parts[2])
			}
		} else {
			m.EpicProjectID, m.EpicBoardID = types.StringNull(), types.StringNull()
		}
		return true, nil
	}
	return false, nil
}

// update sets what changed between prior (nil: just added, from what add already set) and plan.
func (r *boardFieldResource) update(ctx context.Context, plan, prior *boardFieldModel, v versions) error {
	args := map[string]any{"field": plan.Key.ValueString()}
	if prior != nil {
		if !plan.Name.Equal(prior.Name) {
			args["name"] = plan.Name.ValueString()
		}
		if changed(plan.OnCard, &prior.OnCard) {
			args["on_card"] = plan.OnCard.ValueBool()
		}
		if changed(plan.Due, &prior.Due) {
			args["due"] = plan.Due.ValueBool()
		}
	}
	wantSource := known(plan.EpicBoardID) && known(plan.EpicProjectID)
	if prior == nil && wantSource || prior != nil && (!plan.EpicBoardID.Equal(prior.EpicBoardID) || !plan.EpicProjectID.Equal(prior.EpicProjectID)) {
		if wantSource {
			target, err := r.client.Target(ctx, plan.EpicProjectID.ValueString(), plan.EpicBoardID.ValueString())
			if err != nil {
				return err
			}
			args["source"] = target
		} else {
			args["source"] = nil
		}
	}
	if len(args) > 1 {
		var f client.Field
		if err := r.client.Call(ctx, "board_update_field", r.scope(plan, v.guard(args, "field")), &f); err != nil {
			return err
		}
		v.keep("field", f.Version)
	}
	if prior == nil {
		return nil
	}
	if known(plan.BeforeKey) && !plan.BeforeKey.Equal(prior.BeforeKey) {
		if err := r.client.Call(ctx, "board_move_field", r.scope(plan, map[string]any{"field": plan.Key.ValueString(), "before_id": plan.BeforeKey.ValueString()}), nil); err != nil {
			return err
		}
	}
	// the choices: added by name, removed by id
	want := stringSetPlain(ctx, plan.Options)
	have := map[string]string{}
	for name, v := range prior.OptionIDs.Elements() {
		have[name] = v.(types.String).ValueString()
	}
	for name, id := range have {
		if !slices.Contains(want, name) {
			if err := r.client.Call(ctx, "board_delete_field_option", r.scope(plan, map[string]any{"field": plan.Key.ValueString(), "option_id": id}), nil); err != nil && !isGone(err) {
				return err
			}
		}
	}
	for _, name := range want {
		if _, ok := have[name]; !ok {
			if err := r.client.Call(ctx, "board_save_field_option", r.scope(plan, map[string]any{"field": plan.Key.ValueString(), "name": name}), nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func stringSetPlain(ctx context.Context, v types.Set) []string {
	if !known(v) {
		return nil
	}
	var out []string
	v.ElementsAs(ctx, &out, false)
	return out
}

func (r *boardFieldResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardFieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := map[string]any{"kind": plan.Kind.ValueString(), "name": plan.Name.ValueString()}
	if opts := stringSet(ctx, plan.Options, &resp.Diagnostics); len(opts) > 0 {
		args["options"] = opts
	}
	setBool(args, "on_card", plan.OnCard)
	setBool(args, "due", plan.Due)
	setString(args, "before_id", plan.BeforeKey)
	var f client.Field
	if err := r.client.Call(ctx, "board_add_field", r.scope(&plan, args), &f); err != nil {
		apiError(&resp.Diagnostics, "adding the field", err)
		return
	}
	plan.Key = types.StringValue(f.Key)
	v := versions{}
	v.keep("field", f.Version)
	defer func() { resp.Diagnostics.Append(v.save(ctx, resp.Private)...) }()
	if err := r.update(ctx, &plan, nil, v); err != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		apiError(&resp.Diagnostics, "setting up the field", err)
		return
	}
	if _, err := r.read(ctx, &plan, v); err != nil {
		apiError(&resp.Diagnostics, "reading the field", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *boardFieldResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boardFieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := versions{}
	found, err := r.read(ctx, &state, v)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the field", err)
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *boardFieldResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state boardFieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Key = state.Key
	v := loadVersions(ctx, req.Private)
	defer func() { resp.Diagnostics.Append(v.save(ctx, resp.Private)...) }()
	if err := r.update(ctx, &plan, &state, v); err != nil {
		apiError(&resp.Diagnostics, "updating the field", err)
		return
	}
	if _, err := r.read(ctx, &plan, v); err != nil {
		apiError(&resp.Diagnostics, "reading the field", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *boardFieldResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boardFieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Call(ctx, "board_delete_field", r.scope(&state, map[string]any{"field": state.Key.ValueString()}), nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "removing the field", err)
	}
}

func (r *boardFieldResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "board_id", "key")
}
