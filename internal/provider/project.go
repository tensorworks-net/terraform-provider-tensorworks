package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

type projectResource struct{ base }

func newProjectResource() resource.Resource { return &projectResource{} }

type projectModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	ParentID  types.String `tfsdk:"parent_id"`
	OnDestroy types.String `tfsdk:"on_destroy"`
}

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A project, or a subproject when `parent_id` is set. Destroying it archives it (and the projects under it), or with `on_destroy = \"delete\"` deletes it for good once Terraform has destroyed what is in it. A project still holding resources or subprojects Terraform does not manage is not deleted.",
		Attributes: map[string]schema.Attribute{
			"id":   idAttribute("The project id."),
			"name": schema.StringAttribute{Required: true, MarkdownDescription: "1–200 characters."},
			"parent_id": schema.StringAttribute{
				Optional: true, MarkdownDescription: "The parent project, for a subproject. Changing it makes a new project (the API cannot move one).",
				Validators: []validator.String{hexID}, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"on_destroy": onDestroyAttribute(""),
		},
	}
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := map[string]any{"name": plan.Name.ValueString()}
	setString(args, "parent_id", plan.ParentID)
	var p client.Project
	if err := r.client.Call(ctx, "project_create", args, &p); err != nil {
		apiError(&resp.Diagnostics, "creating the project", err)
		return
	}
	plan.ID = types.StringValue(p.ID)
	v := versions{}
	v.keep("project", p.Version)
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.FindProject(ctx, state.ID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "reading the project", err)
		return
	}
	if p == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Name = types.StringValue(p.Name)
	state.ParentID = stringOrNull(p.ParentID)
	v := versions{}
	v.keep("project", p.Version)
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := loadVersions(ctx, req.Private)
	if !plan.Name.Equal(state.Name) {
		var p client.Project
		if err := r.client.Call(ctx, "project_rename", v.guard(map[string]any{"project_id": state.ID.ValueString(), "name": plan.Name.ValueString()}, "project"), &p); err != nil {
			apiError(&resp.Diagnostics, "renaming the project", err)
			return
		}
		v.keep("project", p.Version)
	}
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	if err := r.client.Call(ctx, "project_archive", map[string]any{"project_id": id, "archived": true}, nil); err != nil {
		if !isGone(err) {
			apiError(&resp.Diagnostics, "archiving the project", err)
		}
		return
	}
	if state.OnDestroy.ValueString() == destroyDelete {
		if err := r.client.Call(ctx, "project_delete", map[string]any{"project_id": id}, nil); err != nil && !isGone(err) {
			apiError(&resp.Diagnostics, "deleting the project (it is archived)", err)
		}
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	importOnDestroy(ctx, resp)
}
