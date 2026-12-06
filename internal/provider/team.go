package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// The team: roles, agents, and the access of the people on it. Only an agent with full access can manage it.
// Nothing here invites anyone: a person who joins is a seat, which Pro (past its included seats) and Enterprise
// bill, and the provider never spends the organization's money (client.charges refuses team_invite).

// access is what a role grants, and what a person or agent may open besides its roles.
type access struct {
	Grants    types.Set `tfsdk:"grants"`
	Limits    types.Map `tfsdk:"limits"`
	Abilities types.Set `tfsdk:"abilities"`
}

// what the API answers of access
type accessJSON struct {
	Grants    []string            `json:"grants"`
	Limits    map[string][]string `json:"limits"`
	Abilities []string            `json:"abilities"`
}

var limitsType = types.SetType{ElemType: types.StringType}

func accessAttributes(what string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"grants": schema.SetAttribute{
			ElementType: types.StringType, Optional: true,
			MarkdownDescription: "What " + what + " can open: `<project_id>/all` (a project and its subprojects) or `<project_id>/<space_id>` (one resource).",
		},
		"limits": schema.MapAttribute{
			ElementType: limitsType, Optional: true,
			MarkdownDescription: "For a resource grant, the permissions it opens there, by grant: `{ \"<project_id>/<space_id>\" = [\"upload\"] }`. An empty set is read only. A grant without a limit opens everything.",
		},
		"abilities": schema.SetAttribute{
			ElementType: types.StringType, Optional: true,
			MarkdownDescription: "`grant/create` (make resources in a project, on an `/all` grant), `grant/archive`, `grant/invite` or `grant/remove` (guests).",
		},
	}
}

// args puts the access into a tool's arguments, whole (unset is none).
func (a *access) args(ctx context.Context, args map[string]any, diags *diag.Diagnostics) {
	args["grants"] = orEmpty(stringSet(ctx, a.Grants, diags))
	args["abilities"] = orEmpty(stringSet(ctx, a.Abilities, diags))
	limits := map[string][]string{}
	if known(a.Limits) {
		for grant, v := range a.Limits.Elements() {
			var perms []string
			diags.Append(v.(types.Set).ElementsAs(ctx, &perms, false)...)
			limits[grant] = orEmpty(perms)
		}
	}
	args["limits"] = limits
}

// read sets the access as the API answers it; none reads as unset where the configuration left it so.
func (a *access) read(got accessJSON) {
	a.Grants = setOrNull(got.Grants, a.Grants)
	a.Abilities = setOrNull(got.Abilities, a.Abilities)
	if len(got.Limits) == 0 && !known(a.Limits) {
		a.Limits = types.MapNull(limitsType)
		return
	}
	elems := map[string]attr.Value{}
	for grant, perms := range got.Limits {
		elems[grant] = setOf(perms)
	}
	a.Limits = types.MapValueMust(limitsType, elems)
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func setOrNull(values []string, prior types.Set) types.Set {
	if len(values) == 0 && !known(prior) {
		return types.SetNull(types.StringType)
	}
	return setOf(values)
}

// ---------------------------------------------------------------- tensorworks_role

type roleResource struct{ base }

func newRoleResource() resource.Resource { return &roleResource{} }

type roleModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
	access
}

type roleJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	accessJSON
}

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := accessAttributes("the role")
	attrs["id"] = idAttribute("The role id.")
	attrs["name"] = schema.StringAttribute{Required: true, MarkdownDescription: "1–100 characters."}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A role of the organization: access that people and agents are given together (`role_ids`). Needs an agent with full access. Destroying it deletes the role; those who held it keep the rest of their access.",
		Attributes:          attrs,
	}
}

func (r *roleResource) save(ctx context.Context, m *roleModel, diags *diag.Diagnostics) {
	args := map[string]any{"name": m.Name.ValueString()}
	setString(args, "role_id", m.ID)
	m.access.args(ctx, args, diags)
	if diags.HasError() {
		return
	}
	var saved roleJSON
	if err := r.client.Call(ctx, "team_save_role", args, &saved); err != nil {
		apiError(diags, "saving the role", err)
		return
	}
	m.ID = types.StringValue(saved.ID)
	m.access.read(saved.accessJSON)
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringNull()
	r.save(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var roles []roleJSON
	if err := r.client.Call(ctx, "team_list_roles", nil, &roles); err != nil {
		apiError(&resp.Diagnostics, "reading the role", err)
		return
	}
	for _, role := range roles {
		if role.ID == state.ID.ValueString() {
			state.Name = types.StringValue(role.Name)
			state.access.read(role.accessJSON)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	r.save(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Call(ctx, "team_delete_role", map[string]any{"role_id": state.ID.ValueString()}, nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "deleting the role", err)
	}
}

func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ---------------------------------------------------------------- a collaborator: a person or agent of the team

type collaboratorJSON struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Email   *string  `json:"email"`
	Status  string   `json:"status"`
	Owner   bool     `json:"owner"`
	Admin   bool     `json:"admin"`
	Guest   bool     `json:"guest"`
	OAuth   bool     `json:"oauth"`
	Full    bool     `json:"full"`
	RoleIDs []string `json:"role_ids"`
	accessJSON
	Link  string `json:"link"`
	Token string `json:"token"`
}

func getCollaborator(ctx context.Context, c *client.Client, id string) (*collaboratorJSON, error) {
	var got collaboratorJSON
	err := c.Call(ctx, "team_get", map[string]any{"collaborator_id": id}, &got)
	if client.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &got, nil
}

// the access a person or agent holds besides its roles, and the roles
type heldAccess struct {
	Full    types.Bool `tfsdk:"full"`
	RoleIDs types.Set  `tfsdk:"role_ids"`
	access
}

func heldAttributes(what string) map[string]schema.Attribute {
	attrs := accessAttributes(what)
	attrs["full"] = schema.BoolAttribute{Optional: true, MarkdownDescription: "Full access: everything, as the organization’s owner has, money spent on domains included. Default false."}
	attrs["role_ids"] = schema.SetAttribute{ElementType: types.StringType, Optional: true, MarkdownDescription: "Roles held (`tensorworks_role` ids)."}
	return attrs
}

func (h *heldAccess) args(ctx context.Context, args map[string]any, diags *diag.Diagnostics) {
	args["full"] = h.Full.ValueBool()
	args["role_ids"] = orEmpty(stringSet(ctx, h.RoleIDs, diags))
	h.access.args(ctx, args, diags)
}

func (h *heldAccess) read(got *collaboratorJSON) {
	if got.Full || known(h.Full) {
		h.Full = types.BoolValue(got.Full)
	}
	roles := append([]string(nil), got.RoleIDs...)
	sort.Strings(roles)
	h.RoleIDs = setOrNull(roles, h.RoleIDs)
	h.access.read(got.accessJSON)
}

// given reports whether the configuration gives any of the access (else Terraform leaves it alone)
func (h *heldAccess) given() bool {
	return known(h.Full) || known(h.RoleIDs) || known(h.Grants) || known(h.Limits) || known(h.Abilities)
}

func (h *heldAccess) changed(prior *heldAccess) bool {
	return !h.Full.Equal(prior.Full) || !h.RoleIDs.Equal(prior.RoleIDs) || !h.Grants.Equal(prior.Grants) || !h.Limits.Equal(prior.Limits) || !h.Abilities.Equal(prior.Abilities)
}

func setAccess(ctx context.Context, c *client.Client, id string, h *heldAccess, diags *diag.Diagnostics) *collaboratorJSON {
	args := map[string]any{"collaborator_id": id}
	h.args(ctx, args, diags)
	if diags.HasError() {
		return nil
	}
	var got collaboratorJSON
	if err := c.Call(ctx, "team_set_access", args, &got); err != nil {
		apiError(diags, "setting the access", err)
		return nil
	}
	return &got
}

// ---------------------------------------------------------------- tensorworks_agent

type agentResource struct{ base }

func newAgentResource() resource.Resource { return &agentResource{} }

type agentModel struct {
	ID    types.String `tfsdk:"id"`
	Name  types.String `tfsdk:"name"`
	Token types.String `tfsdk:"token"`
	Link  types.String `tfsdk:"link"`
	heldAccess
}

func (r *agentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent"
}

func (r *agentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := heldAttributes("the agent")
	secret := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: d, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	attrs["id"] = idAttribute("The agent’s id on the team.")
	attrs["name"] = schema.StringAttribute{Required: true, MarkdownDescription: "1–100 characters."}
	attrs["token"] = secret("Its token (`twa_…`), for `Authorization: Bearer` on `/mcp` (this provider’s `agent_token`). Known only to the Terraform that created it: imported agents have none.")
	attrs["link"] = secret("Its MCP link, the same secret in an address. Known only to the Terraform that created it.")
	resp.Schema = schema.Schema{
		MarkdownDescription: "An agent of the organization that can’t sign in, with access of its own (full access, roles or grants; at least one). Needs an agent with full access. Its token is kept in Terraform’s state, so protect the state as you would the token. Destroying it removes the agent: its link and tokens stop working.",
		Attributes:          attrs,
	}
}

func (r *agentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan agentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := map[string]any{"name": plan.Name.ValueString()}
	plan.heldAccess.args(ctx, args, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var made collaboratorJSON
	if err := r.client.Call(ctx, "team_create_agent", args, &made); err != nil {
		apiError(&resp.Diagnostics, "creating the agent", err)
		return
	}
	plan.ID, plan.Token, plan.Link = types.StringValue(made.ID), types.StringValue(made.Token), types.StringValue(made.Link)
	plan.heldAccess.read(&made)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *agentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := getCollaborator(ctx, r.client, state.ID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "reading the agent", err)
		return
	}
	if got == nil || got.Kind != "agent" {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Name = types.StringValue(got.Name)
	state.heldAccess.read(got)
	if state.Token.IsUnknown() {
		state.Token, state.Link = types.StringNull(), types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *agentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state agentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID, plan.Token, plan.Link = state.ID, state.Token, state.Link
	if !plan.Name.Equal(state.Name) {
		if err := r.client.Call(ctx, "team_rename_agent", map[string]any{"collaborator_id": state.ID.ValueString(), "name": plan.Name.ValueString()}, nil); err != nil {
			apiError(&resp.Diagnostics, "renaming the agent", err)
			return
		}
	}
	if plan.heldAccess.changed(&state.heldAccess) {
		got := setAccess(ctx, r.client, state.ID.ValueString(), &plan.heldAccess, &resp.Diagnostics)
		if got == nil {
			return
		}
		plan.heldAccess.read(got)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *agentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state agentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Call(ctx, "team_remove", map[string]any{"collaborator_id": state.ID.ValueString()}, nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "removing the agent", err)
	}
}

func (r *agentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ---------------------------------------------------------------- tensorworks_member

type memberResource struct{ base }

func newMemberResource() resource.Resource { return &memberResource{} }

type memberModel struct {
	ID              types.String `tfsdk:"id"`
	CollaboratorID  types.String `tfsdk:"collaborator_id"`
	Admin           types.Bool   `tfsdk:"admin"`
	RemoveOnDestroy types.Bool   `tfsdk:"remove_on_destroy"`
	Kind            types.String `tfsdk:"kind"`
	Name            types.String `tfsdk:"name"`
	Email           types.String `tfsdk:"email"`
	Status          types.String `tfsdk:"status"`
	heldAccess
}

func (r *memberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_member"
}

func (r *memberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := heldAttributes("they")
	for _, name := range []string{"full", "role_ids", "grants", "limits", "abilities"} {
		switch a := attrs[name].(type) {
		case schema.BoolAttribute:
			a.MarkdownDescription += " Leave every access attribute unset to leave their access alone."
			attrs[name] = a
		}
	}
	computed := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: d}
	}
	attrs["id"] = idAttribute("The same as `collaborator_id`.")
	attrs["collaborator_id"] = schema.StringAttribute{
		Required: true, Validators: []validator.String{hexID}, PlanModifiers: requiresReplaceString,
		MarkdownDescription: "The person (or agent connected with sign-in) on the team, from the `tensorworks_people` data source or the app.",
	}
	attrs["admin"] = schema.BoolAttribute{Optional: true, MarkdownDescription: "Whether they are an admin, who runs the organization’s team and settings. Unset to leave it as it is."}
	attrs["remove_on_destroy"] = schema.BoolAttribute{Optional: true, MarkdownDescription: "Whether destroying this removes them from the team. Default false: they stay, with the access they have, and Terraform stops managing it."}
	attrs["kind"] = computed("`person` or `agent`.")
	attrs["name"] = computed("Their name.")
	attrs["email"] = computed("A person’s email address.")
	attrs["status"] = computed("`invited` until a person accepts, then `active`.")
	resp.Schema = schema.Schema{
		MarkdownDescription: "The access of someone already on the team: a person, or an agent connected with sign-in (`tensorworks_agent` makes agents of its own). " +
			"It never invites anyone, since people who join can be billed as seats: invite people in the app. Needs an agent with full access. The owner’s access can’t be changed.",
		Attributes: attrs,
	}
}

func (r *memberResource) read(got *collaboratorJSON, m *memberModel) {
	m.ID = types.StringValue(got.ID)
	m.Kind, m.Name, m.Status = types.StringValue(got.Kind), types.StringValue(got.Name), types.StringValue(got.Status)
	m.Email = stringOrNull(got.Email)
	if known(m.Admin) {
		m.Admin = types.BoolValue(got.Admin)
	}
	if m.heldAccess.given() {
		m.heldAccess.read(got)
	}
}

func (r *memberResource) apply(ctx context.Context, plan, prior *memberModel, diags *diag.Diagnostics) {
	id := plan.CollaboratorID.ValueString()
	if plan.heldAccess.given() && (prior == nil || plan.heldAccess.changed(&prior.heldAccess)) {
		if setAccess(ctx, r.client, id, &plan.heldAccess, diags) == nil {
			return
		}
	}
	if known(plan.Admin) && (prior == nil || !plan.Admin.Equal(prior.Admin)) {
		if err := r.client.Call(ctx, "team_set_admin", map[string]any{"collaborator_id": id, "admin": plan.Admin.ValueBool()}, nil); err != nil {
			apiError(diags, "setting whether they are an admin", err)
			return
		}
	}
	got, err := getCollaborator(ctx, r.client, id)
	if err == nil && got == nil {
		err = errorf("%s is not on the team", id)
	}
	if err != nil {
		apiError(diags, "reading them", err)
		return
	}
	r.read(got, plan)
}

func (r *memberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan memberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := getCollaborator(ctx, r.client, plan.CollaboratorID.ValueString())
	if err == nil && got == nil {
		err = errorf("%s is not on the team: invite them in the app first", plan.CollaboratorID.ValueString())
	}
	if err != nil {
		apiError(&resp.Diagnostics, "finding them", err)
		return
	}
	r.apply(ctx, &plan, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *memberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state memberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := getCollaborator(ctx, r.client, state.CollaboratorID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "reading them", err)
		return
	}
	if got == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	r.read(got, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *memberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state memberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *memberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state memberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !state.RemoveOnDestroy.ValueBool() {
		return
	}
	if err := r.client.Call(ctx, "team_remove", map[string]any{"collaborator_id": state.CollaboratorID.ValueString()}, nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "removing them from the team", err)
	}
}

func (r *memberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("collaborator_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
