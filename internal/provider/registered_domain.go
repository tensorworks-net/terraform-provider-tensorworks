package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// ---------------------------------------------------------------- the certificate a domain uses

func certificateChoiceAttributes(attrs map[string]schema.Attribute) {
	attrs["certificate_choice"] = optionalString("Which certificate the domain uses: `letsencrypt` (free, renews itself), `existing` (one uploaded with `tensorworks_certificate`) or `paid` (one bought in the app).", oneOf("letsencrypt", "existing", "paid"))
	attrs["certificate_id"] = schema.StringAttribute{
		Optional: true, Computed: true, Validators: []validator.String{hexID}, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		MarkdownDescription: "Which certificate of that kind it uses (default the newest). Ignored for `letsencrypt`.",
	}
}

// applyCertificateChoice sets the choice when the configuration changes it (or the certificate within it).
func applyCertificateChoice(ctx context.Context, c *client.Client, project, domains, domain string, choice, prior, id, priorID types.String) error {
	if !known(choice) || (choice.Equal(prior) && (!known(id) || id.Equal(priorID))) {
		return nil
	}
	args := map[string]any{"domain": domain, "choice": choice.ValueString()}
	if known(id) && choice.ValueString() != "letsencrypt" {
		args["certificate_id"] = id.ValueString()
	}
	return c.Call(ctx, "domain_set_certificate_choice", client.Scope(project, domains, args), nil)
}

func readCertificateChoice(d *client.Domain, choice, id *types.String) {
	*choice = types.StringValue(d.CertificateChoice)
	*id = stringOrNull(d.CertificateID)
}

// ---------------------------------------------------------------- tensorworks_registered_domain

type registeredDomainResource struct{ base }

func newRegisteredDomainResource() resource.Resource { return &registeredDomainResource{} }

type registeredDomainModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	DomainsID         types.String `tfsdk:"domains_id"`
	Domain            types.String `tfsdk:"domain"`
	AutoRenew         types.Bool   `tfsdk:"auto_renew"`
	Locked            types.Bool   `tfsdk:"locked"`
	Privacy           types.Bool   `tfsdk:"privacy"`
	Nameservers       types.List   `tfsdk:"nameservers"`
	FolderID          types.String `tfsdk:"folder_id"`
	CertificateChoice types.String `tfsdk:"certificate_choice"`
	CertificateID     types.String `tfsdk:"certificate_id"`
	Status            types.String `tfsdk:"status"`
	ExpiresAt         types.String `tfsdk:"expires_at"`
}

func (r *registeredDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registered_domain"
}

func (r *registeredDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id":         idAttribute("The domain."),
		"project_id": projectIDAttribute(),
		"domains_id": parentAttribute("The domains resource that holds it."),
		"domain":     domainNameAttribute("The domain, registered in the app already."),
		"auto_renew": schema.BoolAttribute{
			Optional: true, Validators: []validator.Bool{onlyFalse{}},
			MarkdownDescription: "Set `false` to stop it renewing itself. Terraform can only turn renewal off, since renewing is charged; leave it out to leave it as it is.",
		},
		"locked":      optionalBool("Its transfer lock."),
		"privacy":     optionalBool("WHOIS privacy."),
		"nameservers": schema.ListAttribute{ElementType: types.StringType, Optional: true, MarkdownDescription: "Other nameservers (2–13 host names, such as Cloudflare’s), where its records here are no longer served; `[]` to use Tensorworks DNS again. Leave it out to leave them as they are."},
		"folder_id":   schema.StringAttribute{Optional: true, Validators: []validator.String{hexID}, MarkdownDescription: "The `tensorworks_domain_folder` it is listed in."},
		"status":      schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "`active`, `expired`, `moved` and so on."},
		"expires_at":  schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, MarkdownDescription: "When the registration ends."},
	}
	certificateChoiceAttributes(attrs)
	resp.Schema = schema.Schema{
		MarkdownDescription: "The settings of a domain registered in the app: transfer lock, WHOIS privacy, nameservers, folder, certificate, and renewal (off only). " +
			"It never registers, renews or transfers anything; register the domain in the app first. Destroying it leaves the domain as it is.",
		Attributes: attrs,
	}
}

func (r *registeredDomainResource) read(ctx context.Context, m *registeredDomainModel) (bool, error) {
	d, err := r.client.GetDomain(ctx, m.ProjectID.ValueString(), m.DomainsID.ValueString(), m.Domain.ValueString())
	if client.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	m.ID, m.Status = types.StringValue(d.Domain), types.StringValue(d.Status)
	m.ExpiresAt = stringOrNull(d.ExpiresAt)
	m.Locked, m.Privacy = types.BoolValue(d.Locked), types.BoolValue(d.Privacy)
	if known(m.AutoRenew) {
		m.AutoRenew = types.BoolValue(d.AutoRenew)
	}
	if known(m.Nameservers) {
		if d.CustomNameservers {
			m.Nameservers = listOf(d.Nameservers)
		} else {
			m.Nameservers = types.ListValueMust(types.StringType, []attr.Value{})
		}
	}
	m.FolderID = stringOrNull(d.FolderID)
	readCertificateChoice(d, &m.CertificateChoice, &m.CertificateID)
	return true, nil
}

// apply changes what the plan sets that the prior state (as read) does not hold.
func (r *registeredDomainResource) apply(ctx context.Context, plan, prior *registeredDomainModel, diags *diag.Diagnostics) {
	project, domains, domain := plan.ProjectID.ValueString(), plan.DomainsID.ValueString(), plan.Domain.ValueString()
	args := map[string]any{"domain": domain}
	if known(plan.AutoRenew) && !plan.AutoRenew.Equal(prior.AutoRenew) {
		args["auto_renew"] = false
	}
	if known(plan.Locked) && !plan.Locked.Equal(prior.Locked) {
		args["locked"] = plan.Locked.ValueBool()
	}
	if known(plan.Privacy) && !plan.Privacy.Equal(prior.Privacy) {
		args["privacy"] = plan.Privacy.ValueBool()
	}
	if len(args) > 1 {
		if err := r.client.Call(ctx, "domain_update", client.Scope(project, domains, args), nil); err != nil {
			apiError(diags, "changing the domain’s settings", err)
			return
		}
	}
	if known(plan.Nameservers) && !plan.Nameservers.Equal(prior.Nameservers) {
		var ns []string
		diags.Append(plan.Nameservers.ElementsAs(ctx, &ns, false)...)
		var value any = ns
		if len(ns) == 0 {
			value = nil
		}
		if err := r.client.Call(ctx, "domain_set_nameservers", client.Scope(project, domains, map[string]any{"domain": domain, "nameservers": value}), nil); err != nil {
			apiError(diags, "setting the nameservers", err)
			return
		}
	}
	if err := applyDomainFolder(ctx, r.client, project, domains, domain, plan.FolderID, prior.FolderID); err != nil {
		apiError(diags, "moving the domain to its folder", err)
		return
	}
	if err := applyCertificateChoice(ctx, r.client, project, domains, domain, plan.CertificateChoice, prior.CertificateChoice, plan.CertificateID, prior.CertificateID); err != nil {
		apiError(diags, "choosing the certificate", err)
	}
}

func (r *registeredDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan registeredDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetDomain(ctx, plan.ProjectID.ValueString(), plan.DomainsID.ValueString(), plan.Domain.ValueString())
	if client.IsNotFound(err) {
		resp.Diagnostics.AddError("Domain not registered here", plan.Domain.ValueString()+" is not in this domains resource. Terraform never registers domains (it is charged): register it in the app, then apply again.")
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	if d.Hosted {
		resp.Diagnostics.AddError("Domain registered elsewhere", plan.Domain.ValueString()+" is registered at another registrar, with its DNS hosted here: manage it with tensorworks_hosted_domain.")
		return
	}
	prior := plan
	if _, err := r.read(ctx, &prior); err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	// what the configuration leaves out is read as it is; prior holds it so (read only fills what was known)
	prior.AutoRenew, prior.Nameservers = types.BoolValue(d.AutoRenew), listOf(d.Nameservers)
	if !d.CustomNameservers {
		prior.Nameservers = types.ListValueMust(types.StringType, []attr.Value{})
	}
	r.apply(ctx, &plan, &prior, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.read(ctx, &plan); err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *registeredDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state registeredDomainModel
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

func (r *registeredDomainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state registeredDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.read(ctx, &plan); err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete leaves the domain as it is: Terraform stops managing its settings.
func (r *registeredDomainResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (r *registeredDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "domains_id", "domain")
}

// onlyFalse refuses true: renewal is charged, so the provider can only turn it off.
type onlyFalse struct{}

func (onlyFalse) Description(context.Context) string { return "can only be false" }
func (v onlyFalse) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (onlyFalse) ValidateBool(_ context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	if req.ConfigValue.ValueBool() {
		resp.Diagnostics.AddAttributeError(req.Path, "Renewal can only be turned off", "Renewing a domain is charged, and Terraform never spends the organization’s money. Turn renewal on in the app.")
	}
}

// ---------------------------------------------------------------- tensorworks_certificate

type certificateResource struct{ base }

func newCertificateResource() resource.Resource { return &certificateResource{} }

type certificateModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	DomainsID      types.String `tfsdk:"domains_id"`
	Host           types.String `tfsdk:"host"`
	Domain         types.String `tfsdk:"domain"`
	CertificatePEM types.String `tfsdk:"certificate_pem"`
	PrivateKeyPEM  types.String `tfsdk:"private_key_pem"`
	Wait           types.Bool   `tfsdk:"wait"`
	WaitTimeout    types.Int64  `tfsdk:"wait_timeout_minutes"`
	Authority      types.String `tfsdk:"authority"`
	Status         types.String `tfsdk:"status"`
	Names          types.List   `tfsdk:"names"`
	IssuedAt       types.String `tfsdk:"issued_at"`
	ExpiresAt      types.String `tfsdk:"expires_at"`
	Error          types.String `tfsdk:"error"`
}

func (r *certificateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_certificate"
}

func (r *certificateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := func(a schema.StringAttribute) schema.StringAttribute {
		a.PlanModifiers = requiresReplaceString
		return a
	}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An SSL certificate of a domain held in a domains resource: a free one from Let’s Encrypt for `host` (validated by a record put in its zone; it renews itself), " +
			"or one from another authority uploaded for `domain` with its private key, which the domain uses from then on. Certificates bought in the app are charged, so Terraform never orders one. " +
			"Every active domain gets a Let’s Encrypt certificate for itself and its www without this; use it for other names or your own certificate. Destroying it removes the certificate.",
		Attributes: map[string]schema.Attribute{
			"id":                   idAttribute("The certificate id."),
			"project_id":           projectIDAttribute(),
			"domains_id":           parentAttribute("The domains resource."),
			"host":                 replace(schema.StringAttribute{Optional: true, MarkdownDescription: "Order a Let’s Encrypt certificate for this name (a domain held here or a name under it, such as `api.example.com`)."}),
			"domain":               replace(schema.StringAttribute{Optional: true, MarkdownDescription: "Upload a certificate for this domain (with `certificate_pem` and `private_key_pem`)."}),
			"certificate_pem":      schema.StringAttribute{Optional: true, PlanModifiers: replaceOnceKnown, MarkdownDescription: "The certificate and its chain, in any order, as PEM. No read answers it, so for an imported certificate give the one already uploaded: it is recorded, not uploaded again."},
			"private_key_pem":      schema.StringAttribute{Optional: true, Sensitive: true, PlanModifiers: replaceOnceKnown, MarkdownDescription: "Its unencrypted private key, as PEM. Kept in the state: protect the state."},
			"wait":                 schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true), MarkdownDescription: "Wait at create until a Let’s Encrypt certificate is issued. Default true."},
			"wait_timeout_minutes": schema.Int64Attribute{Optional: true, MarkdownDescription: "How long `wait` waits. Default 10."},
			"authority":            schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "`letsencrypt` or `uploaded`."},
			"status":               schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "`pending`, `issued`, `failed` or `expired`."},
			"names":                schema.ListAttribute{ElementType: types.StringType, Computed: true, PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}, MarkdownDescription: "The names it is for."},
			"issued_at":            schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "When it was issued."},
			"expires_at":           schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "When it expires (a Let’s Encrypt one renews itself before)."},
			"error":                schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "What is wrong with it, if anything (why an order failed, or an uploaded one is expired, self-signed or lacks its chain)."},
		},
	}
}

func (r *certificateResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m certificateModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Host.IsUnknown() || m.Domain.IsUnknown() {
		return
	}
	order, upload := !m.Host.IsNull(), !m.Domain.IsNull()
	switch {
	case order == upload:
		resp.Diagnostics.AddError("Choose one kind of certificate", "Give host (a Let’s Encrypt certificate) or domain with certificate_pem and private_key_pem (one uploaded), not both.")
	case upload && (m.CertificatePEM.IsNull() || m.PrivateKeyPEM.IsNull()):
		resp.Diagnostics.AddAttributeError(path.Root("certificate_pem"), "Certificate missing", "An uploaded certificate needs certificate_pem and private_key_pem.")
	case order && (!m.CertificatePEM.IsNull() || !m.PrivateKeyPEM.IsNull()):
		resp.Diagnostics.AddAttributeError(path.Root("certificate_pem"), "Not for Let’s Encrypt", "certificate_pem and private_key_pem are for uploading a certificate for domain.")
	}
}

func (r *certificateResource) fill(m *certificateModel, c *client.Certificate) {
	m.ID, m.Authority, m.Status, m.Error = types.StringValue(c.ID), types.StringValue(c.Authority), types.StringValue(c.Status), types.StringValue(c.Error)
	m.Names = listOf(append([]string{c.Domain}, c.SANs...))
	m.IssuedAt, m.ExpiresAt = stringOrNull(c.IssuedAt), stringOrNull(c.ExpiresAt)
}

func (r *certificateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan certificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, domains := plan.ProjectID.ValueString(), plan.DomainsID.ValueString()
	var got client.Certificate
	if known(plan.Host) {
		// authority left out is Let's Encrypt; client.charges refuses opensrs anyway
		if err := r.client.Call(ctx, "domain_order_certificate", client.Scope(project, domains, map[string]any{"host": plan.Host.ValueString(), "authority": "letsencrypt"}), &got); err != nil {
			apiError(&resp.Diagnostics, "ordering the certificate", err)
			return
		}
	} else {
		args := map[string]any{"domain": plan.Domain.ValueString(), "certificate": plan.CertificatePEM.ValueString(), "key": plan.PrivateKeyPEM.ValueString()}
		if err := r.client.Call(ctx, "domain_upload_certificate", client.Scope(project, domains, args), &got); err != nil {
			apiError(&resp.Diagnostics, "uploading the certificate", err)
			return
		}
	}
	r.fill(&plan, &got)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if known(plan.Host) && plan.Wait.ValueBool() {
		timeout := 10 * time.Minute
		if known(plan.WaitTimeout) {
			timeout = time.Duration(plan.WaitTimeout.ValueInt64()) * time.Minute
		}
		deadline := time.Now().Add(timeout)
		for got.Status == "pending" {
			if time.Now().After(deadline) {
				resp.Diagnostics.AddError("Certificate still pending", "Let’s Encrypt has not issued it after "+timeout.String()+". It goes on being validated; apply again later, or raise wait_timeout_minutes.")
				return
			}
			select {
			case <-ctx.Done():
				apiError(&resp.Diagnostics, "waiting for the certificate", ctx.Err())
				return
			case <-time.After(10 * time.Second):
			}
			if err := r.client.Call(ctx, "domain_check_certificate", client.Scope(project, domains, map[string]any{"certificate_id": got.ID}), &got); err != nil {
				apiError(&resp.Diagnostics, "checking the certificate", err)
				return
			}
		}
		r.fill(&plan, &got)
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
	if got.Status == "failed" || (got.Error != "" && got.Status != "issued") {
		resp.Diagnostics.AddError("Certificate not usable", got.Error)
	} else if got.Error != "" {
		resp.Diagnostics.AddWarning("Certificate has a problem", got.Error)
	}
}

func (r *certificateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state certificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var got client.Certificate
	err := r.client.Call(ctx, "domain_get_certificate", client.Scope(state.ProjectID.ValueString(), state.DomainsID.ValueString(), map[string]any{"certificate_id": state.ID.ValueString()}), &got)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the certificate", err)
		return
	}
	if state.Wait.IsNull() {
		state.Wait = types.BoolValue(true)
	}
	if state.Host.IsNull() && state.Domain.IsNull() { // imported: a Let's Encrypt one is known by its name
		if got.Authority == "letsencrypt" {
			state.Host = types.StringValue(got.Domain)
		} else {
			state.Domain = types.StringValue(got.Domain)
		}
	}
	r.fill(&state, &got)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update changes only how creating waits, and records the PEMs an imported certificate's configuration gives
// (everything else replaces it).
func (r *certificateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state certificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Wait, state.WaitTimeout = plan.Wait, plan.WaitTimeout
	state.CertificatePEM, state.PrivateKeyPEM = plan.CertificatePEM, plan.PrivateKeyPEM
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *certificateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state certificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "domain_remove_certificate", client.Scope(state.ProjectID.ValueString(), state.DomainsID.ValueString(), map[string]any{"certificate_id": state.ID.ValueString()}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "removing the certificate", err)
	}
}

func (r *certificateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "domains_id", "id")
}
