package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// tensorworks_board

type boardModel struct {
	SpaceModel
	Columns          types.List   `tfsdk:"columns"`
	Mode             types.String `tfsdk:"mode"`
	SprintDays       types.Int64  `tfsdk:"sprint_days"`
	SprintNoun       types.String `tfsdk:"sprint_noun"`
	CardPrefix       types.String `tfsdk:"card_prefix"`
	Backlog          types.String `tfsdk:"backlog"`
	DefaultColumnIDs types.Map    `tfsdk:"default_column_ids"`
}

func optionalString(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: description, Validators: validators, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
}

func optionalInt(description string, validators ...validator.Int64) schema.Int64Attribute {
	return schema.Int64Attribute{Optional: true, Computed: true, MarkdownDescription: description, Validators: validators, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}}
}

func optionalBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Optional: true, Computed: true, MarkdownDescription: description, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
}

// changed reports a setting the configuration gives that differs from what the state holds (prior nil: creating).
func changed[T attr.Value](plan T, prior *T) bool {
	return known(plan) && (prior == nil || !plan.Equal(*prior))
}

func newBoardResource() resource.Resource {
	return &spaceResource[boardModel]{spec: spaceSpec[boardModel]{
		kind: "board", typeName: "board",
		description: "A Kanban board in a project. A new board starts with `columns`, or To do, In progress and Done (see `default_column_ids` to manage them with `tensorworks_board_column`).",
		attrs: map[string]schema.Attribute{
			"columns": schema.ListNestedAttribute{
				Optional:            true,
				MarkdownDescription: "The columns the board is created with, in order (1–50), instead of To do, In progress and Done. Used only when the board is created: change its columns afterwards with `tensorworks_board_column`, adopting these through `default_column_ids`.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Required: true, MarkdownDescription: "1–100 characters, unique on the board ignoring case."},
					"done": schema.BoolAttribute{Optional: true, MarkdownDescription: "Whether its cards count as finished. Default false."},
				}},
			},
			"mode":        optionalString("`kanban` (cards flow through the columns) or `sprints` (cards are planned from a backlog into sprints). Switching to sprints without a backlog adds a Backlog column.", oneOf("kanban", "sprints")),
			"sprint_days": optionalInt("The usual length of a sprint, in days."),
			"sprint_noun": optionalString("What the board calls a sprint, such as Iteration or Cycle."),
			"card_prefix": optionalString("The prefix card numbers read with (`S` makes S-44). Changing it renumbers every card."),
			"backlog": schema.StringAttribute{
				Optional: true, Validators: []validator.String{stringValidator{`^$|^[^/]{1,100}$|^[0-9a-f]{32}/[0-9a-f]{32}/[0-9a-f]{32}$`, "a column name, project_id/board_id/column_id, or empty"}},
				MarkdownDescription: "The column sprints are planned from and unfinished cards return to: the name of one of this board’s columns (such as `Backlog`; a name, since a column of the board can’t be referenced from the board), or `<project_id>/<board_id>/<column_id>` for another board’s; `\"\"` for none. Left out, it stays as it is.",
			},
			"default_column_ids": schema.MapAttribute{
				ElementType: types.StringType, Computed: true, PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The columns the board was created with, by name (`To do`, `In progress`, `Done`). Pass one as a `tensorworks_board_column`’s `adopt_column_id` to manage it.",
			},
		},
		space: func(m *boardModel) *SpaceModel { return &m.SpaceModel },
		create: func(ctx context.Context, m *boardModel, args map[string]any) error {
			if !known(m.Columns) {
				return nil
			}
			var cols []struct {
				Name types.String `tfsdk:"name"`
				Done types.Bool   `tfsdk:"done"`
			}
			if diags := m.Columns.ElementsAs(ctx, &cols, false); diags.HasError() {
				return errorf("reading columns: %v", diags)
			}
			out := make([]map[string]any, len(cols))
			for i, col := range cols {
				out[i] = map[string]any{"name": col.Name.ValueString(), "done": col.Done.ValueBool()}
			}
			args["columns"] = out
			return nil
		},
		apply: func(ctx context.Context, c *client.Client, plan, prior *boardModel, v versions) error {
			args := map[string]any{}
			var p struct {
				Mode, SprintNoun, CardPrefix *types.String
				SprintDays                   *types.Int64
			}
			if prior != nil {
				p.Mode, p.SprintNoun, p.CardPrefix, p.SprintDays = &prior.Mode, &prior.SprintNoun, &prior.CardPrefix, &prior.SprintDays
			}
			if changed(plan.Mode, p.Mode) {
				args["mode"] = plan.Mode.ValueString()
			}
			if changed(plan.SprintNoun, p.SprintNoun) {
				args["sprint_noun"] = plan.SprintNoun.ValueString()
			}
			if changed(plan.CardPrefix, p.CardPrefix) {
				args["card_prefix"] = plan.CardPrefix.ValueString()
			}
			if changed(plan.SprintDays, p.SprintDays) {
				args["sprint_days"] = plan.SprintDays.ValueInt64()
			}
			var priorBacklog *types.String
			if prior != nil {
				priorBacklog = &prior.Backlog
			}
			if changed(plan.Backlog, priorBacklog) {
				value, err := backlogTarget(ctx, c, plan)
				if err != nil {
					return err
				}
				args["backlog"] = value
			}
			if len(args) == 0 {
				return nil
			}
			var settings client.BoardSettings
			if err := c.Call(ctx, "board_update_settings", client.Scope(plan.ProjectID.ValueString(), plan.ID.ValueString(), v.guard(args, "settings")), &settings); err != nil {
				return err
			}
			v.keep("settings", settings.Version)
			return nil
		},
		read: func(ctx context.Context, c *client.Client, m *boardModel, created bool, v versions) error {
			b, err := c.GetBoard(ctx, m.ProjectID.ValueString(), m.ID.ValueString())
			if err != nil {
				return err
			}
			v.keep("settings", b.Settings.Version)
			m.Mode = types.StringValue(b.Settings.Mode)
			m.SprintDays = types.Int64Value(b.Settings.SprintDays)
			m.SprintNoun = types.StringValue(b.Settings.SprintNoun)
			m.CardPrefix = types.StringValue(b.Settings.CardPrefix)
			if known(m.Backlog) {
				m.Backlog = backlogShown(b.Settings.Backlog, m, b.Columns)
			}
			if created || m.DefaultColumnIDs.IsNull() || m.DefaultColumnIDs.IsUnknown() {
				ids := map[string]attr.Value{}
				for _, col := range b.Columns {
					ids[col.Name] = types.StringValue(col.ID)
				}
				m.DefaultColumnIDs = types.MapValueMust(types.StringType, ids)
			}
			return nil
		},
	}}
}

// tensorworks_board_column

type boardColumnResource struct{ base }

func newBoardColumnResource() resource.Resource { return &boardColumnResource{} }

type boardColumnModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	BoardID       types.String `tfsdk:"board_id"`
	AdoptColumnID types.String `tfsdk:"adopt_column_id"`
	BeforeID      types.String `tfsdk:"before_column_id"`
	Name          types.String `tfsdk:"name"`
	Done          types.Bool   `tfsdk:"done"`
	WIPLimit      types.Int64  `tfsdk:"wip_limit"`
	HideAfterDays types.Int64  `tfsdk:"hide_after_days"`
	ShowLatest    types.Int64  `tfsdk:"show_latest"`
	ForwardTo     types.String `tfsdk:"forward_to"`
}

func (r *boardColumnResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_board_column"
}

func (r *boardColumnResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A column of a Kanban board. It goes before `before_column_id`, or else at the end, in the order Terraform creates them. Destroying one deletes it, which the API refuses while it holds cards.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("The column id."),
			"project_id": projectIDAttribute(),
			"board_id":   parentAttribute("The board."),
			"adopt_column_id": schema.StringAttribute{
				Optional: true, Validators: []validator.String{hexID}, PlanModifiers: []planmodifier.String{adoptedColumnPlan},
				MarkdownDescription: "Manage a column the board already has (one of `tensorworks_board.default_column_ids`) instead of adding one. Changing it makes a new column, except to name the column this already is (after an import, say).",
			},
			"before_column_id": schema.StringAttribute{
				Optional: true, Validators: []validator.String{hexID},
				MarkdownDescription: "The column it comes just before (another `tensorworks_board_column`’s `id`). Columns given this way keep that order: one moved in the app is moved back. Unset to leave its place alone.",
			},
			"name":            schema.StringAttribute{Required: true, MarkdownDescription: "1–100 characters."},
			"done":            optionalBool("Whether its cards count as finished (sprints and burndowns count them so)."),
			"wip_limit":       schema.Int64Attribute{Optional: true, MarkdownDescription: "How many cards it should hold at most; the board marks it when it holds more. Unset for none."},
			"hide_after_days": schema.Int64Attribute{Optional: true, MarkdownDescription: "Hide cards that entered it more than this many days ago behind View all. Unset for never."},
			"show_latest":     schema.Int64Attribute{Optional: true, MarkdownDescription: "Show only this many of its latest cards, the rest behind View all. Unset for all."},
			"forward_to": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "A column of another board where cards moved into this one go on to, as `owner_id/project_id/board_id/column_id`. Unset for none.",
			},
		},
	}
}

// adopt_column_id replaces the column when it changes, unless it now names the column this already is: an
// imported column whose configuration adopts it is the same column, and must not be deleted and made again.
var adoptedColumnPlan = stringplanmodifier.RequiresReplaceIf(
	func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		var id types.String
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
		resp.RequiresReplace = !(known(req.PlanValue) && req.PlanValue.Equal(id))
	},
	"Replaces the column when this changes, unless it names the column this already is.",
	"Replaces the column when this changes, unless it names the column this already is.",
)

func (r *boardColumnResource) scope(m *boardColumnModel, more map[string]any) map[string]any {
	return client.Scope(m.ProjectID.ValueString(), m.BoardID.ValueString(), more)
}

// rename and move, each from the version it last read
func (r *boardColumnResource) rename(ctx context.Context, m *boardColumnModel, v versions) error {
	var col client.Column
	if err := r.client.Call(ctx, "board_rename_column", r.scope(m, v.guard(map[string]any{"column_id": m.ID.ValueString(), "name": m.Name.ValueString()}, "column")), &col); err != nil {
		return err
	}
	v.keep("column", col.Version)
	return nil
}

func (r *boardColumnResource) move(ctx context.Context, m *boardColumnModel, v versions) error {
	args := map[string]any{"column_id": m.ID.ValueString(), "before_id": nil}
	setString(args, "before_id", m.BeforeID)
	var cols []client.Column
	if err := r.client.Call(ctx, "board_move_column", r.scope(m, args), &cols); err != nil {
		return err
	}
	for _, col := range cols {
		if col.ID == m.ID.ValueString() {
			v.keep("column", col.Version)
		}
	}
	return nil
}

func (r *boardColumnResource) setOptions(ctx context.Context, plan *boardColumnModel, prior *boardColumnModel, v versions) error {
	args := map[string]any{"column_id": plan.ID.ValueString()}
	var pDone *types.Bool
	pWIP, pHide, pShow, pFwd := types.Int64Null(), types.Int64Null(), types.Int64Null(), types.StringNull()
	if prior != nil {
		pDone, pWIP, pHide, pShow, pFwd = &prior.Done, prior.WIPLimit, prior.HideAfterDays, prior.ShowLatest, prior.ForwardTo
	}
	if changed(plan.Done, pDone) {
		args["done"] = plan.Done.ValueBool()
	}
	for _, o := range []struct {
		key         string
		plan, prior types.Int64
	}{{"wip_limit", plan.WIPLimit, pWIP}, {"hide_after_days", plan.HideAfterDays, pHide}, {"show_latest", plan.ShowLatest, pShow}} {
		if !o.plan.Equal(o.prior) {
			setNullableInt(args, o.key, o.plan, o.prior)
		}
	}
	if !plan.ForwardTo.Equal(pFwd) {
		setNullableString(args, "forward_to", plan.ForwardTo, pFwd)
	}
	if len(args) == 1 {
		return nil
	}
	var col client.Column
	if err := r.client.Call(ctx, "board_set_column_options", r.scope(plan, v.guard(args, "column")), &col); err != nil {
		return err
	}
	v.keep("column", col.Version)
	return nil
}

func (r *boardColumnResource) read(ctx context.Context, m *boardColumnModel, v versions) (bool, error) {
	b, err := r.client.GetBoard(ctx, m.ProjectID.ValueString(), m.BoardID.ValueString())
	if client.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for i, col := range b.Columns {
		if col.ID != m.ID.ValueString() {
			continue
		}
		v.keep("column", col.Version)
		// where it is, for a column whose place is given (its place unmanaged otherwise)
		if known(m.BeforeID) {
			m.BeforeID = types.StringNull()
			if i+1 < len(b.Columns) {
				m.BeforeID = types.StringValue(b.Columns[i+1].ID)
			}
		}
		m.Name = types.StringValue(col.Name)
		m.Done = types.BoolValue(col.Done)
		m.WIPLimit = int64OrNull(col.WIPLimit)
		m.HideAfterDays = int64OrNull(col.HideAfterDays)
		m.ShowLatest = int64OrNull(col.ShowLatest)
		m.ForwardTo = stringOrNull(col.ForwardTo)
		return true, nil
	}
	return false, nil
}

func (r *boardColumnResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardColumnModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := versions{}
	defer func() { resp.Diagnostics.Append(v.save(ctx, resp.Private)...) }()
	if known(plan.AdoptColumnID) {
		plan.ID = plan.AdoptColumnID
		current := plan
		found, err := r.read(ctx, &current, v)
		if err == nil && !found {
			err = errorf("the board has no column %s", plan.ID.ValueString())
		}
		if err == nil && current.Name.ValueString() != plan.Name.ValueString() {
			err = r.rename(ctx, &plan, v)
		}
		if err == nil && known(plan.BeforeID) && !plan.BeforeID.Equal(current.BeforeID) {
			err = r.move(ctx, &plan, v)
		}
		if err == nil {
			err = r.setOptions(ctx, &plan, &current, v)
		}
		if err != nil {
			apiError(&resp.Diagnostics, "adopting the column", err)
			return
		}
	} else {
		args := map[string]any{"name": plan.Name.ValueString()}
		setString(args, "before_id", plan.BeforeID)
		var col client.Column
		if err := r.client.Call(ctx, "board_add_column", r.scope(&plan, args), &col); err != nil {
			apiError(&resp.Diagnostics, "adding the column", err)
			return
		}
		plan.ID = types.StringValue(col.ID)
		v.keep("column", col.Version)
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		if err := r.setOptions(ctx, &plan, nil, v); err != nil {
			apiError(&resp.Diagnostics, "setting the column’s options", err)
			return
		}
	}
	if _, err := r.read(ctx, &plan, v); err != nil {
		apiError(&resp.Diagnostics, "reading the column", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *boardColumnResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boardColumnModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := versions{}
	found, err := r.read(ctx, &state, v)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the column", err)
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *boardColumnResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state boardColumnModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	v := loadVersions(ctx, req.Private)
	defer func() { resp.Diagnostics.Append(v.save(ctx, resp.Private)...) }()
	if !plan.Name.Equal(state.Name) {
		if err := r.rename(ctx, &plan, v); err != nil {
			apiError(&resp.Diagnostics, "renaming the column", err)
			return
		}
	}
	if known(plan.BeforeID) && !plan.BeforeID.Equal(state.BeforeID) {
		if err := r.move(ctx, &plan, v); err != nil {
			apiError(&resp.Diagnostics, "moving the column", err)
			return
		}
	}
	if err := r.setOptions(ctx, &plan, &state, v); err != nil {
		apiError(&resp.Diagnostics, "setting the column’s options", err)
		return
	}
	if _, err := r.read(ctx, &plan, v); err != nil {
		apiError(&resp.Diagnostics, "reading the column", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *boardColumnResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boardColumnModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "board_delete_column", client.Scope(state.ProjectID.ValueString(), state.BoardID.ValueString(), map[string]any{"column_id": state.ID.ValueString()}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "deleting the column", err)
	}
}

func (r *boardColumnResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "board_id", "id")
}

// backlogTarget is the backlog as board_update_settings takes it: owner_id/project_id/space_id/column_id, or nil.
func backlogTarget(ctx context.Context, c *client.Client, m *boardModel) (any, error) {
	given := m.Backlog.ValueString()
	if given == "" {
		return nil, nil
	}
	parts := strings.Split(given, "/")
	if len(parts) == 1 {
		b, err := c.GetBoard(ctx, m.ProjectID.ValueString(), m.ID.ValueString())
		if err != nil {
			return nil, err
		}
		id := ""
		for _, col := range b.Columns {
			if strings.EqualFold(col.Name, given) {
				id = col.ID
			}
		}
		if id == "" {
			return nil, errorf("the board has no column named %q for its backlog", given)
		}
		parts = []string{m.ProjectID.ValueString(), m.ID.ValueString(), id}
	}
	return c.Target(ctx, parts...)
}

// backlogShown is the backlog read back in the form the configuration gives it (a column of this board by name).
func backlogShown(remote *string, m *boardModel, columns []client.Column) types.String {
	if remote == nil || *remote == "" {
		return types.StringValue("")
	}
	parts := strings.Split(*remote, "/")
	if len(parts) != 4 {
		return types.StringValue(*remote)
	}
	if !strings.Contains(m.Backlog.ValueString(), "/") && parts[1] == m.ProjectID.ValueString() && parts[2] == m.ID.ValueString() {
		for _, col := range columns {
			if col.ID == parts[3] {
				if strings.EqualFold(col.Name, m.Backlog.ValueString()) {
					return m.Backlog // as configured, whatever its case
				}
				return types.StringValue(col.Name)
			}
		}
	}
	return types.StringValue(strings.Join(parts[1:], "/"))
}
