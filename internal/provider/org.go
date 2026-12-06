package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// The organization's own settings (org_get), which only an agent with full access changes. Its plan is read only.

type orgJSON struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	OwnerID      string  `json:"owner_id"`
	Plan         string  `json:"plan"`
	MaxFileBytes *int64  `json:"max_file_bytes"`
	Choices      []int64 `json:"max_file_bytes_choices"`
	Adding       struct {
		Manual    bool `json:"manual"`
		Domain    bool `json:"domain"`
		Directory bool `json:"directory"`
	} `json:"adding"`
	Branding struct {
		HideFooter bool               `json:"hide_footer"`
		Colors     map[string]*string `json:"colors"`
		Logo       *string            `json:"logo"`
	} `json:"branding"`
	Domains []orgDomainJSON `json:"domains"`
	Version string          `json:"version"`
}

type orgDomainJSON struct {
	Domain       string `json:"domain"`
	Verified     bool   `json:"verified"`
	Verification struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"verification"`
}

func getOrg(ctx context.Context, c *client.Client) (*orgJSON, error) {
	var o orgJSON
	return &o, c.Call(ctx, "org_get", nil, &o)
}

// ---------------------------------------------------------------- tensorworks_organization

type organizationResource struct{ base }

func newOrganizationResource() resource.Resource { return &organizationResource{} }

type organizationModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	MaxFileBytes types.Int64  `tfsdk:"max_file_bytes"`
	AddManual    types.Bool   `tfsdk:"add_manual"`
	AddDomain    types.Bool   `tfsdk:"add_domain"`
	AddDirectory types.Bool   `tfsdk:"add_directory"`
	Colors       types.Map    `tfsdk:"colors"`
	HideFooter   types.Bool   `tfsdk:"hide_footer"`
	LogoBase64   types.String `tfsdk:"logo_base64"`
	LogoSHA256   types.String `tfsdk:"logo_sha256"`
	Plan         types.String `tfsdk:"plan"`
	OwnerID      types.String `tfsdk:"owner_id"`
}

func (r *organizationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization"
}

func (r *organizationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: d, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The settings of the organization the provider’s agent works in (there is one: creating this adopts it). Settings left unset are left as they are. " +
			"Needs an agent with full access. Its plan is read only: change it in the app. Destroying this leaves the organization as it is.",
		Attributes: map[string]schema.Attribute{
			"id":             idAttribute("The organization id."),
			"name":           optionalString("Its name, 1–100 characters."),
			"max_file_bytes": optionalInt("The largest file its people may upload, one of the sizes the app offers (10 MiB to 50 GiB). The default is 5 GiB."),
			"add_manual":     optionalBool("Whether admins invite people by email. At least one way of adding people stays on."),
			"add_domain":     optionalBool("Enterprise: whether people at its verified email domains (`tensorworks_org_domain`) join on their own."),
			"add_directory":  optionalBool("Enterprise: whether its directory adds and removes people."),
			"colors": schema.MapAttribute{
				ElementType: types.StringType, Optional: true,
				MarkdownDescription: "Branding colors by field, each `#rrggbb`. Enterprise accepts any readable colors; other plans only a preset color scheme, every color given. Only the fields given are managed.",
			},
			"hide_footer": optionalBool("Enterprise: whether the sidebar’s footer is hidden."),
			"logo_base64": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Enterprise: the logo shown in place of the Tensorworks mark, as base64 (`filebase64(\"logo.png\")`): a PNG, JPEG or WebP already scaled to fit 640×144 pixels, at most 384 KiB. `\"\"` for none. Left out, the logo is left as it is.",
			},
			"logo_sha256": schema.StringAttribute{Computed: true, MarkdownDescription: "The SHA-256 of the logo the organization shows, null for none."},
			"plan":        computed("`free`, `pro` or `enterprise`."),
			"owner_id":    computed("The owner’s account id."),
		},
	}
}

func (r *organizationResource) read(o *orgJSON, m *organizationModel) {
	m.ID, m.Name, m.Plan, m.OwnerID = types.StringValue(o.ID), types.StringValue(o.Name), types.StringValue(o.Plan), types.StringValue(o.OwnerID)
	m.MaxFileBytes = int64OrNull(o.MaxFileBytes)
	m.AddManual, m.AddDomain, m.AddDirectory = types.BoolValue(o.Adding.Manual), types.BoolValue(o.Adding.Domain), types.BoolValue(o.Adding.Directory)
	m.HideFooter = types.BoolValue(o.Branding.HideFooter)
	m.LogoSHA256 = stringOrNull(o.Branding.Logo)
	// the configured logo stays as given while the organization shows it; a logo changed in the app reads as its hash
	if known(m.LogoBase64) && logoHash(m.LogoBase64.ValueString()) != m.LogoSHA256.ValueString() {
		if o.Branding.Logo == nil {
			m.LogoBase64 = types.StringValue("")
		} else {
			m.LogoBase64 = types.StringValue("sha256:" + *o.Branding.Logo)
		}
	}
	// only the colors the configuration gives
	if known(m.Colors) {
		elems := map[string]attr.Value{}
		for field := range m.Colors.Elements() {
			if c := o.Branding.Colors[field]; c != nil {
				elems[field] = types.StringValue(*c)
			} else {
				elems[field] = types.StringNull()
			}
		}
		m.Colors = types.MapValueMust(types.StringType, elems)
	}
}

func (r *organizationResource) apply(ctx context.Context, plan, prior *organizationModel, v versions) error {
	args := map[string]any{}
	if changed(plan.Name, &prior.Name) {
		args["name"] = plan.Name.ValueString()
	}
	if changed(plan.MaxFileBytes, &prior.MaxFileBytes) {
		args["max_file_bytes"] = plan.MaxFileBytes.ValueInt64()
	}
	for _, way := range []struct {
		key         string
		plan, prior types.Bool
	}{{"add_manual", plan.AddManual, prior.AddManual}, {"add_domain", plan.AddDomain, prior.AddDomain}, {"add_directory", plan.AddDirectory, prior.AddDirectory}} {
		if changed(way.plan, &way.prior) {
			args[way.key] = way.plan.ValueBool()
		}
	}
	if len(args) > 0 {
		var o orgJSON
		if err := r.client.Call(ctx, "org_update", v.guard(args, "org"), &o); err != nil {
			return err
		}
		v.keep("org", o.Version)
	}
	branding := map[string]any{}
	if changed(plan.HideFooter, &prior.HideFooter) {
		branding["hide_footer"] = plan.HideFooter.ValueBool()
	}
	if known(plan.Colors) && !plan.Colors.Equal(prior.Colors) {
		colors := map[string]any{}
		for field, c := range plan.Colors.Elements() {
			if s := c.(types.String); known(s) {
				colors[field] = s.ValueString()
			} else {
				colors[field] = nil
			}
		}
		branding["colors"] = colors
	}
	if len(branding) > 0 {
		var o orgJSON
		if err := r.client.Call(ctx, "org_set_branding", v.guard(branding, "org"), &o); err != nil {
			return err
		}
		v.keep("org", o.Version)
	}
	if known(plan.LogoBase64) && !plan.LogoBase64.Equal(prior.LogoBase64) {
		args := map[string]any{"content_base64": nil}
		if given := plan.LogoBase64.ValueString(); given != "" {
			args["content_base64"] = given
		}
		var o orgJSON
		if err := r.client.Call(ctx, "org_set_logo", v.guard(args, "org"), &o); err != nil {
			return err
		}
		v.keep("org", o.Version)
	}
	return nil
}

// logoHash is the SHA-256 of a logo given as base64 ("" for none, or what isn't base64).
func logoHash(given string) string {
	bytes, err := base64.StdEncoding.DecodeString(given)
	if given == "" || err != nil {
		return ""
	}
	sum := sha256.Sum256(bytes)
	return hex.EncodeToString(sum[:])
}

func (r *organizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan organizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	o, err := getOrg(ctx, r.client)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the organization", err)
		return
	}
	var current organizationModel
	current.Colors = types.MapNull(types.StringType)
	r.read(o, &current)
	v := versions{}
	v.keep("org", o.Version)
	if err := r.apply(ctx, &plan, &current, v); err != nil {
		apiError(&resp.Diagnostics, "changing the organization", err)
		return
	}
	if o, err = getOrg(ctx, r.client); err != nil {
		apiError(&resp.Diagnostics, "reading the organization", err)
		return
	}
	r.read(o, &plan)
	v.keep("org", o.Version)
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *organizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state organizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	o, err := getOrg(ctx, r.client)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the organization", err)
		return
	}
	r.read(o, &state)
	v := versions{}
	v.keep("org", o.Version)
	resp.Diagnostics.Append(v.save(ctx, resp.Private)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *organizationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state organizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := loadVersions(ctx, req.Private)
	defer func() { resp.Diagnostics.Append(v.save(ctx, resp.Private)...) }()
	if err := r.apply(ctx, &plan, &state, v); err != nil {
		apiError(&resp.Diagnostics, "changing the organization", err)
		return
	}
	o, err := getOrg(ctx, r.client)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the organization", err)
		return
	}
	r.read(o, &plan)
	v.keep("org", o.Version)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *organizationResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (r *organizationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ---------------------------------------------------------------- tensorworks_org_domain

type orgDomainResource struct{ base }

func newOrgDomainResource() resource.Resource { return &orgDomainResource{} }

type orgDomainModel struct {
	ID                types.String `tfsdk:"id"`
	Domain            types.String `tfsdk:"domain"`
	Verify            types.Bool   `tfsdk:"verify"`
	VerifyTimeout     types.Int64  `tfsdk:"verify_timeout_minutes"`
	Verified          types.Bool   `tfsdk:"verified"`
	VerificationName  types.String `tfsdk:"verification_name"`
	VerificationValue types.String `tfsdk:"verification_value"`
}

func (r *orgDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_org_domain"
}

func (r *orgDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: d, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An email domain of the organization (Enterprise). Once verified, its people at that domain can join on their own (`add_domain` on `tensorworks_organization`). " +
			"It is verified by a TXT record `verification_name` = `verification_value`, which a `tensorworks_dns_record` can add when the domain’s DNS is here. Needs an agent with full access. Destroying it removes the domain; its people stay.",
		Attributes: map[string]schema.Attribute{
			"id":     idAttribute("The domain."),
			"domain": domainNameAttribute("The domain, such as `example.com`."),
			"verify": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Wait at create for the TXT record to be answered and verify the domain (make this depend on the record). Default false: verify it in the app.",
			},
			"verify_timeout_minutes": schema.Int64Attribute{Optional: true, MarkdownDescription: "How long `verify` waits. Default 30."},
			"verified":               schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the domain is verified."},
			"verification_name":      computed("The TXT record’s name."),
			"verification_value":     computed("The TXT record’s value."),
		},
	}
}

func (r *orgDomainResource) read(ctx context.Context, m *orgDomainModel) (bool, error) {
	o, err := getOrg(ctx, r.client)
	if err != nil {
		return false, err
	}
	for _, d := range o.Domains {
		if d.Domain == m.Domain.ValueString() {
			m.ID, m.Verified = types.StringValue(d.Domain), types.BoolValue(d.Verified)
			m.VerificationName, m.VerificationValue = types.StringValue(d.Verification.Name), types.StringValue(d.Verification.Value)
			return true, nil
		}
	}
	return false, nil
}

func (r *orgDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan orgDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	domain := plan.Domain.ValueString()
	var added orgDomainJSON
	if err := r.client.Call(ctx, "org_add_domain", map[string]any{"domain": domain}, &added); err != nil {
		apiError(&resp.Diagnostics, "adding the domain", err)
		return
	}
	plan.ID, plan.Verified = types.StringValue(added.Domain), types.BoolValue(added.Verified)
	plan.VerificationName, plan.VerificationValue = types.StringValue(added.Verification.Name), types.StringValue(added.Verification.Value)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if plan.Verify.ValueBool() && !added.Verified {
		timeout := 30 * time.Minute
		if known(plan.VerifyTimeout) {
			timeout = time.Duration(plan.VerifyTimeout.ValueInt64()) * time.Minute
		}
		if err := untilDone(ctx, timeout, func() error {
			return r.client.Call(ctx, "org_verify_domain", map[string]any{"domain": domain}, nil)
		}); err != nil {
			apiError(&resp.Diagnostics, "verifying the domain", err)
			return
		}
	}
	if _, err := r.read(ctx, &plan); err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *orgDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state orgDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.read(ctx, &state)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *orgDomainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state orgDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	plan.ID, plan.Verified, plan.VerificationName, plan.VerificationValue = state.ID, state.Verified, state.VerificationName, state.VerificationValue
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *orgDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state orgDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Call(ctx, "org_remove_domain", map[string]any{"domain": state.Domain.ValueString()}, nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "removing the domain", err)
	}
}

func (r *orgDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

// untilDone calls try every 20 seconds until it succeeds or timeout passes (a DNS record being waited for).
func untilDone(ctx context.Context, timeout time.Duration, try func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := try()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return errorf("gave up after %s: %w", timeout, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Second):
		}
	}
}

// ---------------------------------------------------------------- tensorworks_sign_in

type signInDataSource struct{ dsBase }

func newSignInDataSource() datasource.DataSource { return &signInDataSource{} }

type signInJSON struct {
	Plan string `json:"plan"`
	SSO  struct {
		Ready       bool `json:"ready"`
		Connections []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"connections"`
	} `json:"sso"`
	Directory struct {
		Ready       bool `json:"ready"`
		Directories []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Type  string `json:"type"`
			State string `json:"state"`
		} `json:"directories"`
	} `json:"directory"`
}

var (
	connectionType = types.ObjectType{AttrTypes: map[string]attr.Type{"id": types.StringType, "name": types.StringType, "type": types.StringType}}
	directoryType  = types.ObjectType{AttrTypes: map[string]attr.Type{"id": types.StringType, "name": types.StringType, "type": types.StringType, "state": types.StringType}}
)

type signInModel struct {
	Plan           types.String `tfsdk:"plan"`
	SSOReady       types.Bool   `tfsdk:"sso_ready"`
	Connections    types.List   `tfsdk:"sso_connections"`
	DirectoryReady types.Bool   `tfsdk:"directory_ready"`
	Directories    types.List   `tfsdk:"directories"`
}

func (d *signInDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sign_in"
}

func (d *signInDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "How the organization’s people sign in through its identity provider (Enterprise): the single sign-on connections and the directories syncing people in. Read only: they are connected in WorkOS’s Admin Portal from Manage org. Needs an agent with full access.",
		Attributes: map[string]dsschema.Attribute{
			"plan":            dsschema.StringAttribute{Computed: true, MarkdownDescription: "The organization’s plan; outside `enterprise` the rest is empty."},
			"sso_ready":       dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether single sign-on can be set up on this server."},
			"sso_connections": dsschema.ListAttribute{ElementType: connectionType, Computed: true, MarkdownDescription: "The identity providers connected: `id`, `name`, `type` (such as `OktaSAML`)."},
			"directory_ready": dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether directory sync can be set up on this server."},
			"directories":     dsschema.ListAttribute{ElementType: directoryType, Computed: true, MarkdownDescription: "The directories syncing people in: `id`, `name`, `type`, `state`."},
		},
	}
}

func (d *signInDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var got signInJSON
	if err := d.client.Call(ctx, "org_get_sign_in", nil, &got); err != nil {
		apiError(&resp.Diagnostics, "reading how people sign in", err)
		return
	}
	conns, dirs := []attr.Value{}, []attr.Value{}
	for _, c := range got.SSO.Connections {
		conns = append(conns, types.ObjectValueMust(connectionType.AttrTypes, map[string]attr.Value{"id": types.StringValue(c.ID), "name": types.StringValue(c.Name), "type": types.StringValue(c.Type)}))
	}
	for _, x := range got.Directory.Directories {
		dirs = append(dirs, types.ObjectValueMust(directoryType.AttrTypes, map[string]attr.Value{"id": types.StringValue(x.ID), "name": types.StringValue(x.Name), "type": types.StringValue(x.Type), "state": types.StringValue(x.State)}))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, signInModel{
		Plan: types.StringValue(got.Plan), SSOReady: types.BoolValue(got.SSO.Ready), Connections: types.ListValueMust(connectionType, conns),
		DirectoryReady: types.BoolValue(got.Directory.Ready), Directories: types.ListValueMust(directoryType, dirs),
	})...)
}
