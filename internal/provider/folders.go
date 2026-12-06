package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// tensorworks_file_folder and tensorworks_domain_folder: a named folder in a tree, renamed and moved in place.

type folderModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	SpaceID   types.String `tfsdk:"space_id"`
	Name      types.String `tfsdk:"name"`
	ParentID  types.String `tfsdk:"parent_id"`
}

type folderTools struct {
	typeName, description, spaceDescription string
	create, rename, move, del, list         string
	movable                                 bool
	moveArg, idArg                          string
}

type folderResource struct {
	base
	t folderTools
}

func newFileFolderResource() resource.Resource {
	return &folderResource{t: folderTools{
		typeName: "file_folder", description: "A folder of a files resource (or of a board’s, chatroom’s or website’s files). Destroying it deletes it.",
		spaceDescription: "The files resource (or board, chatroom or website).",
		create:           "file_create_folder", rename: "file_rename_folder", move: "file_move_folder", del: "file_delete_folder", list: "file_list_folders",
		movable: true, idArg: "folder_id", moveArg: "parent_id",
	}}
}

func newDomainFolderResource() resource.Resource {
	return &folderResource{t: folderTools{
		typeName: "domain_folder", description: "A folder that groups domains in a domains resource (see `folder_id` on a domain). Changing its name or parent makes a new folder: the API cannot rename or move one.",
		spaceDescription: "The domains resource.",
		create:           "domain_create_folder", del: "domain_delete_folder", list: "domain_list", idArg: "folder_id",
	}}
}

func (r *folderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.t.typeName
}

func (r *folderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	name := schema.StringAttribute{Required: true, MarkdownDescription: "Its name, unique in its parent ignoring case, without slashes."}
	parent := schema.StringAttribute{Optional: true, Validators: []validator.String{hexID}, MarkdownDescription: "The folder it is in; unset for the top level."}
	if !r.t.movable {
		name.PlanModifiers = requiresReplaceString
		parent.PlanModifiers = requiresReplaceString
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: r.t.description,
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, MarkdownDescription: "The folder id. Renaming or moving a folder gives it a new id."},
			"project_id": projectIDAttribute(),
			"space_id":   parentAttribute(r.t.spaceDescription),
			"name":       name,
			"parent_id":  parent,
		},
	}
}

func (r *folderResource) scope(m *folderModel, more map[string]any) map[string]any {
	return client.Scope(m.ProjectID.ValueString(), m.SpaceID.ValueString(), more)
}

func (r *folderResource) folders(ctx context.Context, m *folderModel) ([]client.Folder, error) {
	if r.t.list == "domain_list" {
		l, err := r.client.ListDomains(ctx, m.ProjectID.ValueString(), m.SpaceID.ValueString())
		if err != nil {
			return nil, err
		}
		out := make([]client.Folder, len(l.Folders))
		for i, f := range l.Folders {
			out[i] = client.Folder{ID: f.ID, Name: f.Name, ParentID: f.ParentID}
		}
		return out, nil
	}
	return r.client.ListFileFolders(ctx, m.ProjectID.ValueString(), m.SpaceID.ValueString())
}

// find answers the folder the state names: by its id, or else by the id it was created with (a rename or move
// gives it a new id).
func (r *folderResource) find(ctx context.Context, m *folderModel, lineage string) (*client.Folder, error) {
	// a file folder is read by id (one call, however many folders); one renamed or moved in the app is found by its lineage
	if r.t.list == "file_list_folders" {
		f, err := r.client.GetFileFolder(ctx, m.ProjectID.ValueString(), m.SpaceID.ValueString(), m.ID.ValueString())
		if err != nil || f != nil {
			return f, err
		}
	}
	folders, err := r.folders(ctx, m)
	if err != nil {
		return nil, err
	}
	for i, f := range folders {
		if f.ID == m.ID.ValueString() {
			return &folders[i], nil
		}
	}
	for i, f := range folders {
		if lineage != "" && f.Lineage() == lineage {
			return &folders[i], nil
		}
	}
	return nil, nil
}

func lineageOf(ctx context.Context, private interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
}, fallback string) string {
	b, _ := private.GetKey(ctx, "line")
	if len(b) > 2 {
		return strings.Trim(string(b), `"`)
	}
	return fallback
}

func (r *folderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan folderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := map[string]any{"name": plan.Name.ValueString()}
	setString(args, "parent_id", plan.ParentID)
	var f client.Folder
	if err := r.client.Call(ctx, r.t.create, r.scope(&plan, args), &f); err != nil {
		apiError(&resp.Diagnostics, "creating the folder", err)
		return
	}
	plan.ID = types.StringValue(f.ID)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, "line", []byte(`"`+f.Lineage()+`"`))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *folderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state folderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.find(ctx, &state, lineageOf(ctx, req.Private, state.ID.ValueString()))
	if client.IsNotFound(err) || err == nil && f == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the folder", err)
		return
	}
	state.ID, state.Name, state.ParentID = types.StringValue(f.ID), types.StringValue(f.Name), stringOrNull(f.ParentID)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, "line", []byte(`"`+f.Lineage()+`"`))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *folderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state folderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lineage := lineageOf(ctx, req.Private, state.ID.ValueString())
	// each change may give the folder a new id: look it up again before the next
	current := state
	refresh := func() bool {
		f, err := r.find(ctx, &current, lineage)
		if err == nil && f == nil {
			err = errorf("the folder is gone")
		}
		if err != nil {
			apiError(&resp.Diagnostics, "reading the folder", err)
			return false
		}
		current.ID = types.StringValue(f.ID)
		return true
	}
	if !plan.Name.Equal(state.Name) {
		if err := r.client.Call(ctx, r.t.rename, r.scope(&state, map[string]any{r.t.idArg: current.ID.ValueString(), "name": plan.Name.ValueString()}), nil); err != nil {
			apiError(&resp.Diagnostics, "renaming the folder", err)
			return
		}
		if !refresh() {
			return
		}
	}
	if !plan.ParentID.Equal(state.ParentID) {
		args := map[string]any{r.t.idArg: current.ID.ValueString(), r.t.moveArg: nil}
		setString(args, r.t.moveArg, plan.ParentID)
		if err := r.client.Call(ctx, r.t.move, r.scope(&state, args), nil); err != nil {
			apiError(&resp.Diagnostics, "moving the folder", err)
			return
		}
		if !refresh() {
			return
		}
	}
	plan.ID = current.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *folderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state folderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Call(ctx, r.t.del, r.scope(&state, map[string]any{r.t.idArg: state.ID.ValueString()}), nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "deleting the folder", err)
	}
}

func (r *folderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "space_id", "id")
}
