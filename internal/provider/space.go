package provider

import (
	"context"
	"fmt"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// SpaceModel is what every kind of resource in a project has. (The API calls a project's resources spaces.)
type SpaceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Name      types.String `tfsdk:"name"`
	OnDestroy types.String `tfsdk:"on_destroy"`
}

// spaceSpec describes one kind: its own attributes, what it is created with besides its name (create), how its
// settings are pushed (apply, prior nil on create) and read back (read). Kinds without settings leave them nil.
// apply and read keep the versions of what they read and send them (versions: "space" is the resource's own).
type spaceSpec[M any] struct {
	kind, typeName, description string
	attrs                       map[string]schema.Attribute
	space                       func(*M) *SpaceModel
	create                      func(ctx context.Context, m *M, args map[string]any) error
	apply                       func(ctx context.Context, c *client.Client, plan, prior *M, v versions) error
	read                        func(ctx context.Context, c *client.Client, m *M, created bool, v versions) error
}

type spaceResource[M any] struct {
	base
	spec spaceSpec[M]
}

func (r *spaceResource[M]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.spec.typeName
}

func (r *spaceResource[M]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id":         idAttribute("The resource id (the API’s `space_id`)."),
		"project_id": projectIDAttribute(),
		"name":       schema.StringAttribute{Required: true, MarkdownDescription: "1–200 characters, unique among resources of this kind in the project."},
		"on_destroy": onDestroyAttribute(""),
	}
	maps.Copy(attrs, r.spec.attrs)
	resp.Schema = schema.Schema{
		MarkdownDescription: r.spec.description + " Destroying it archives it, or with `on_destroy = \"delete\"` deletes it for good.",
		Attributes:          attrs,
	}
}

func (r *spaceResource[M]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s := r.spec.space(&plan)
	args := map[string]any{"project_id": s.ProjectID.ValueString(), "kind": r.spec.kind, "name": s.Name.ValueString()}
	if r.spec.create != nil {
		if err := r.spec.create(ctx, &plan, args); err != nil {
			resp.Diagnostics.AddError("Invalid "+r.spec.typeName, err.Error())
			return
		}
	}
	var created client.Space
	if err := r.client.Call(ctx, "project_create_space", args, &created); err != nil {
		apiError(&resp.Diagnostics, "creating the "+r.spec.kind, err)
		return
	}
	s.ID = types.StringValue(created.ID)
	v := versions{}
	v.keep("space", created.Version)
	// saved at once, so a failure setting it up leaves it known (and tainted) rather than lost
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	defer func() { resp.Diagnostics.Append(v.save(ctx, resp.Private)...) }()
	if r.spec.apply != nil {
		if err := r.spec.apply(ctx, r.client, &plan, nil, v); err != nil {
			apiError(&resp.Diagnostics, "setting up the "+r.spec.kind, err)
			return
		}
	}
	if r.spec.read != nil {
		if err := r.spec.read(ctx, r.client, &plan, true, v); err != nil {
			apiError(&resp.Diagnostics, "reading the "+r.spec.kind, err)
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *spaceResource[M]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state M
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s := r.spec.space(&state)
	found, err := r.client.FindSpace(ctx, s.ProjectID.ValueString(), s.ID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "reading the "+r.spec.kind, err)
		return
	}
	if found == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if err := client.MustKind(found, r.spec.kind); err != nil {
		resp.Diagnostics.AddError("Wrong kind of resource", err.Error())
		return
	}
	s.Name = types.StringValue(found.Name)
	v := versions{}
	v.keep("space", found.Version)
	if r.spec.read != nil {
		if err := r.spec.read(ctx, r.client, &state, false, v); err != nil {
			apiError(&resp.Diagnostics, "reading the "+r.spec.kind, err)
			return
		}
	}
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *spaceResource[M]) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, s := r.spec.space(&plan), r.spec.space(&state)
	p.ID = s.ID
	v := loadVersions(ctx, req.Private)
	defer func() { resp.Diagnostics.Append(v.save(ctx, resp.Private)...) }()
	if !p.Name.Equal(s.Name) {
		var renamed client.Space
		err := r.client.Call(ctx, "project_rename_space", v.guard(map[string]any{"project_id": s.ProjectID.ValueString(), "space_id": s.ID.ValueString(), "name": p.Name.ValueString()}, "space"), &renamed)
		if err != nil {
			apiError(&resp.Diagnostics, "renaming the "+r.spec.kind, err)
			return
		}
		v.keep("space", renamed.Version)
	}
	if r.spec.apply != nil {
		if err := r.spec.apply(ctx, r.client, &plan, &state, v); err != nil {
			apiError(&resp.Diagnostics, "updating the "+r.spec.kind, err)
			return
		}
	}
	if r.spec.read != nil {
		if err := r.spec.read(ctx, r.client, &plan, false, v); err != nil {
			apiError(&resp.Diagnostics, "reading the "+r.spec.kind, err)
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *spaceResource[M]) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state M
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s := r.spec.space(&state)
	where := map[string]any{"project_id": s.ProjectID.ValueString(), "space_id": s.ID.ValueString()}
	err := r.client.Call(ctx, "project_archive_space", map[string]any{"project_id": where["project_id"], "space_id": where["space_id"], "archived": true}, nil)
	if err != nil {
		if !isGone(err) {
			apiError(&resp.Diagnostics, "archiving the "+r.spec.kind, err)
		}
		return
	}
	if s.OnDestroy.ValueString() == destroyDelete {
		if err := r.client.Call(ctx, "project_delete_space", where, nil); err != nil && !isGone(err) {
			apiError(&resp.Diagnostics, "deleting the "+r.spec.kind+" (it is archived)", err)
		}
	}
}

func (r *spaceResource[M]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "id")
	importOnDestroy(ctx, resp)
}

func isGone(err error) bool { return client.IsNotFound(err) }

// Kinds with nothing but a name.

type nameOnly struct{ SpaceModel }

func plainSpace(kind, typeName, description string) func() resource.Resource {
	return func() resource.Resource {
		return &spaceResource[nameOnly]{spec: spaceSpec[nameOnly]{kind: kind, typeName: typeName, description: description, space: func(m *nameOnly) *SpaceModel { return &m.SpaceModel }}}
	}
}

var (
	newChatroomResource = plainSpace("chat", "chatroom", "A chatroom in a project.")
	newFilesResource    = plainSpace("files", "files", "A files resource in a project: encrypted files in folders (see `tensorworks_file_folder`).")
	newDomainsResource  = plainSpace("domains", "domains", "A domains resource in a project: domains registered or hosted here, their DNS and certificates.")
)

// errorf is fmt.Errorf, for spec functions.
var errorf = fmt.Errorf
