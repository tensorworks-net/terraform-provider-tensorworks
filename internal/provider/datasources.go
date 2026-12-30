package provider

import (
	"context"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// ---------------------------------------------------------------- tensorworks_whoami

type whoamiDataSource struct{ dsBase }

func newWhoamiDataSource() datasource.DataSource { return &whoamiDataSource{} }

type whoamiModel struct {
	OrganizationID types.String `tfsdk:"organization_id"`
	UserID         types.String `tfsdk:"user_id"`
	AgentID        types.String `tfsdk:"agent_id"`
	Name           types.String `tfsdk:"name"`
	FullAccess     types.Bool   `tfsdk:"full_access"`
}

func (d *whoamiDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_whoami"
}

func (d *whoamiDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The agent the provider works as, the person it acts for, and its organization. The organization’s id is also its Home project’s id.",
		Attributes: map[string]schema.Attribute{
			"organization_id": schema.StringAttribute{Computed: true, MarkdownDescription: "The organization (and its Home project)."},
			"user_id":         schema.StringAttribute{Computed: true, MarkdownDescription: "The account the agent acts for: who its work is by."},
			"agent_id":        schema.StringAttribute{Computed: true, MarkdownDescription: "The agent’s id."},
			"name":            schema.StringAttribute{Computed: true, MarkdownDescription: "The agent’s name."},
			"full_access":     schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether it has full access (needed to create, rename or archive projects and resources, and to spend money)."},
		},
	}
}

func (d *whoamiDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	me, err := d.client.Me(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the agent", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, whoamiModel{
		OrganizationID: types.StringValue(me.Organization), UserID: types.StringValue(me.UserID), AgentID: types.StringValue(me.ID), Name: types.StringValue(me.Name), FullAccess: types.BoolValue(me.Access == "full"),
	})...)
}

// ---------------------------------------------------------------- tensorworks_project

type projectDataSource struct{ dsBase }

func newProjectDataSource() datasource.DataSource { return &projectDataSource{} }

type projectDSModel struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	ParentID types.String `tfsdk:"parent_id"`
}

func (d *projectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (d *projectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A project the agent can open, by id or by name (and `parent_id`, for a subproject). `name = \"Home\"` is the organization’s Home, listed while it holds any resource outside a project.",
		Attributes: map[string]schema.Attribute{
			"id":        schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "The project id."},
			"name":      schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "The project’s name."},
			"parent_id": schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Its parent project, for a subproject."},
		},
	}
}

func (d *projectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg projectDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !known(cfg.ID) && !known(cfg.Name) {
		resp.Diagnostics.AddError("Which project?", "Give id or name.")
		return
	}
	projects, err := d.client.ListProjects(ctx, false)
	if err != nil {
		apiError(&resp.Diagnostics, "listing projects", err)
		return
	}
	var matches []client.Project
	for _, p := range projects {
		if known(cfg.ID) && p.ID != cfg.ID.ValueString() || known(cfg.Name) && p.Name != cfg.Name.ValueString() {
			continue
		}
		if known(cfg.ParentID) && (p.ParentID == nil || *p.ParentID != cfg.ParentID.ValueString()) {
			continue
		}
		matches = append(matches, p)
	}
	if len(matches) != 1 {
		resp.Diagnostics.AddError("Project not found", "Expected one project to match, found "+itoaInt(len(matches))+". Narrow it with id or parent_id.")
		return
	}
	p := matches[0]
	resp.Diagnostics.Append(resp.State.Set(ctx, projectDSModel{ID: types.StringValue(p.ID), Name: types.StringValue(p.Name), ParentID: stringOrNull(p.ParentID)})...)
}

// ---------------------------------------------------------------- tensorworks_space

type spaceDataSource struct{ dsBase }

func newSpaceDataSource() datasource.DataSource { return &spaceDataSource{} }

type spaceDSModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Kind        types.String `tfsdk:"kind"`
	Name        types.String `tfsdk:"name"`
	Permissions types.List   `tfsdk:"permissions"`
}

func (d *spaceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_space"
}

func (d *spaceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A resource of a project (board, chatroom, files, calendar, website or domains), by id or by kind and name. Use it for what Terraform did not create.",
		Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "The resource id."},
			"project_id":  schema.StringAttribute{Required: true, MarkdownDescription: "Its project."},
			"kind":        schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "`board`, `chat`, `files`, `calendar`, `website` or `domains`."},
			"name":        schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Its name."},
			"permissions": schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "The agent’s permissions there: null for everything, empty for read only."},
		},
	}
}

func (d *spaceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg spaceDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	spaces, err := d.client.ListSpaces(ctx, cfg.ProjectID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "listing the project’s resources", err)
		return
	}
	var matches []client.Space
	for _, s := range spaces {
		if known(cfg.ID) && s.ID != cfg.ID.ValueString() || known(cfg.Kind) && s.Kind != cfg.Kind.ValueString() || known(cfg.Name) && s.Name != cfg.Name.ValueString() {
			continue
		}
		matches = append(matches, s)
	}
	if len(matches) != 1 {
		resp.Diagnostics.AddError("Resource not found", "Expected one resource of the project to match, found "+itoaInt(len(matches))+".")
		return
	}
	s := matches[0]
	perms := types.ListNull(types.StringType)
	if s.Permissions != nil {
		perms = listOf(s.Permissions)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, spaceDSModel{ID: types.StringValue(s.ID), ProjectID: cfg.ProjectID, Kind: types.StringValue(s.Kind), Name: types.StringValue(s.Name), Permissions: perms})...)
}

// ---------------------------------------------------------------- tensorworks_people

type peopleDataSource struct{ dsBase }

func newPeopleDataSource() datasource.DataSource { return &peopleDataSource{} }

type peopleModel struct {
	ProjectID types.String `tfsdk:"project_id"`
	SpaceID   types.String `tfsdk:"space_id"`
	People    types.List   `tfsdk:"people"`
	ByEmail   types.Map    `tfsdk:"by_email"`
}

var personType = types.ObjectType{AttrTypes: map[string]attr.Type{"id": types.StringType, "name": types.StringType, "email": types.StringType, "handle": types.StringType}}

func (d *peopleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_people"
}

func (d *peopleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The people of the organization a resource is open to (who may be assigned or mentioned there).",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{Required: true, MarkdownDescription: "The resource’s project."},
			"space_id":   schema.StringAttribute{Required: true, MarkdownDescription: "The resource."},
			"people":     schema.ListAttribute{ElementType: personType, Computed: true, MarkdownDescription: "Each person’s `id`, `name`, `email` and `handle`."},
			"by_email":   schema.MapAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "Each person’s id, by email."},
		},
	}
}

func (d *peopleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg peopleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var people []client.Person
	if err := d.client.Call(ctx, "list_people", client.Scope(cfg.ProjectID.ValueString(), cfg.SpaceID.ValueString(), nil), &people); err != nil {
		apiError(&resp.Diagnostics, "listing people", err)
		return
	}
	list, byEmail := make([]attr.Value, len(people)), map[string]attr.Value{}
	for i, p := range people {
		list[i] = types.ObjectValueMust(personType.AttrTypes, map[string]attr.Value{"id": types.StringValue(p.ID), "name": types.StringValue(p.Name), "email": types.StringValue(p.Email), "handle": types.StringValue(p.Handle)})
		if p.Email != "" {
			byEmail[p.Email] = types.StringValue(p.ID)
		}
	}
	cfg.People = types.ListValueMust(personType, list)
	cfg.ByEmail = types.MapValueMust(types.StringType, byEmail)
	resp.Diagnostics.Append(resp.State.Set(ctx, cfg)...)
}

func itoaInt(n int) string { return strconv.Itoa(n) }

// ---------------------------------------------------------------- tensorworks_team

type teamDataSource struct{ dsBase }

func newTeamDataSource() datasource.DataSource { return &teamDataSource{} }

type teamModel struct {
	Members types.List `tfsdk:"members"`
	ByEmail types.Map  `tfsdk:"by_email"`
	ByName  types.Map  `tfsdk:"agents_by_name"`
}

var memberType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id": types.StringType, "kind": types.StringType, "name": types.StringType, "email": types.StringType, "status": types.StringType,
	"owner": types.BoolType, "admin": types.BoolType, "guest": types.BoolType, "full": types.BoolType, "role_ids": types.ListType{ElemType: types.StringType},
}}

func (d *teamDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (d *teamDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The organization’s team: its people (invited until they accept). Use `by_email` to find the id a `tensorworks_member` takes. Needs an agent with full access.",
		Attributes: map[string]schema.Attribute{
			"members":  schema.ListAttribute{ElementType: memberType, Computed: true, MarkdownDescription: "Each one’s `id`, `kind` (`person`), `name`, `email`, `status`, `owner`, `admin`, `guest`, `full` and `role_ids`."},
			"by_email": schema.MapAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "Each person’s id, by email (lowercase)."},
			"agents_by_name": schema.MapAttribute{
				ElementType: types.StringType, Computed: true, MarkdownDescription: "Empty: agents belong to the people who connect them, and are no longer listed on the team.",
				DeprecationMessage: "Agents belong to the people who connect them, and are no longer listed on the team. This is always empty.",
			},
		},
	}
}

func (d *teamDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var team []collaboratorJSON
	if err := d.client.Call(ctx, "team_list", nil, &team); err != nil {
		apiError(&resp.Diagnostics, "listing the team", err)
		return
	}
	list, byEmail, byName := make([]attr.Value, len(team)), map[string]attr.Value{}, map[string]attr.Value{}
	for i, c := range team {
		email := ""
		if c.Email != nil {
			email = strings.ToLower(*c.Email)
		}
		list[i] = types.ObjectValueMust(memberType.AttrTypes, map[string]attr.Value{
			"id": types.StringValue(c.ID), "kind": types.StringValue(c.Kind), "name": types.StringValue(c.Name), "email": emptyAsNull(email), "status": types.StringValue(c.Status),
			"owner": types.BoolValue(c.Owner), "admin": types.BoolValue(c.Admin), "guest": types.BoolValue(c.Guest), "full": types.BoolValue(c.Full), "role_ids": listOf(orEmpty(c.RoleIDs)),
		})
		if c.Kind == "person" && email != "" {
			byEmail[email] = types.StringValue(c.ID)
		}
		if c.Kind == "agent" {
			byName[c.Name] = types.StringValue(c.ID)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, teamModel{
		Members: types.ListValueMust(memberType, list), ByEmail: types.MapValueMust(types.StringType, byEmail), ByName: types.MapValueMust(types.StringType, byName),
	})...)
}
