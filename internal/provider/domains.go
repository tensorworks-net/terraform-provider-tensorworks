package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

func domainNameAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{Required: true, MarkdownDescription: description, PlanModifiers: requiresReplaceString}
}

// applyDomainFolder moves a tensorworks_registered_domain or tensorworks_hosted_domain to its folder.
func applyDomainFolder(ctx context.Context, c *client.Client, project, domains, domain string, plan, prior types.String) error {
	if plan.Equal(prior) || plan.IsUnknown() {
		return nil
	}
	args := map[string]any{"domain": domain, "folder_id": nil}
	setString(args, "folder_id", plan)
	return c.Call(ctx, "domain_move", client.Scope(project, domains, args), nil)
}

// ---------------------------------------------------------------- tensorworks_hosted_domain

type hostedDomainResource struct{ base }

func newHostedDomainResource() resource.Resource { return &hostedDomainResource{} }

type hostedDomainModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	DomainsID         types.String `tfsdk:"domains_id"`
	Domain            types.String `tfsdk:"domain"`
	FolderID          types.String `tfsdk:"folder_id"`
	Verify            types.Bool   `tfsdk:"verify"`
	CopyRecords       types.Bool   `tfsdk:"copy_records"`
	VerifyTimeout     types.Int64  `tfsdk:"verify_timeout_minutes"`
	VerificationName  types.String `tfsdk:"verification_name"`
	VerificationValue types.String `tfsdk:"verification_value"`
	Status            types.String `tfsdk:"status"`
	Nameservers       types.List   `tfsdk:"nameservers"`
	CertificateChoice types.String `tfsdk:"certificate_choice"`
	CertificateID     types.String `tfsdk:"certificate_id"`
}

func (r *hostedDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosted_domain"
}

func (r *hostedDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: d, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	attrs := map[string]schema.Attribute{}
	certificateChoiceAttributes(attrs)
	resp.Schema = schema.Schema{
		MarkdownDescription: "The DNS of a domain registered elsewhere, hosted here (a paid plan). It is `verifying` until the TXT record `verification_name` = `verification_value` is answered at the DNS it uses now, " +
			"then `delegating` until its registrar points it at `nameservers`, then `active`. Verifying copies the records its DNS answers with into the zone here, unless `copy_records` is false. Destroying it deletes its zone at once.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("The domain."),
			"project_id": projectIDAttribute(),
			"domains_id": parentAttribute("The domains resource."),
			"domain":     domainNameAttribute("The domain, such as `example.net`."),
			"folder_id":  schema.StringAttribute{Optional: true, Validators: []validator.String{hexID}, MarkdownDescription: "The `tensorworks_domain_folder` it is listed in."},
			"verify": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Wait at create for the TXT record to be answered and verify the domain (add the record at its current DNS, for instance with that DNS host’s provider, and make this depend on it). Default false.",
			},
			"verify_timeout_minutes": schema.Int64Attribute{Optional: true, MarkdownDescription: "How long `verify` waits. Default 30."},
			"copy_records": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Whether verifying copies the records the domain’s current DNS answers with. Default true. Set false when its records are `tensorworks_dns_record`s, so the copies do not duplicate them.",
			},
			"verification_name":  computed("The TXT record’s name."),
			"verification_value": computed("The TXT record’s value."),
			"status":             schema.StringAttribute{Computed: true, MarkdownDescription: "`verifying`, `delegating`, `active` or `moved`."},
			"nameservers":        schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "The nameservers to give the domain at its registrar."},
			"certificate_choice": attrs["certificate_choice"],
			"certificate_id":     attrs["certificate_id"],
		},
	}
}

func (r *hostedDomainResource) read(ctx context.Context, m *hostedDomainModel) (bool, error) {
	d, err := r.client.GetDomain(ctx, m.ProjectID.ValueString(), m.DomainsID.ValueString(), m.Domain.ValueString())
	if client.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	m.ID = types.StringValue(d.Domain)
	m.Status = types.StringValue(d.Status)
	m.Nameservers = listOf(d.Nameservers)
	m.FolderID = stringOrNull(d.FolderID)
	readCertificateChoice(d, &m.CertificateChoice, &m.CertificateID)
	if d.Verification != nil {
		m.VerificationName, m.VerificationValue = types.StringValue(d.Verification.Name), types.StringValue(d.Verification.Value)
	} else if m.VerificationName.IsUnknown() {
		m.VerificationName, m.VerificationValue = types.StringNull(), types.StringNull()
	}
	return true, nil
}

func (r *hostedDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan hostedDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, domains, domain := plan.ProjectID.ValueString(), plan.DomainsID.ValueString(), plan.Domain.ValueString()
	var added struct{ Domain, Name, Value string }
	if err := r.client.Call(ctx, "domain_add_hosted", client.Scope(project, domains, map[string]any{"domain": domain}), &added); err != nil {
		apiError(&resp.Diagnostics, "adding the domain", err)
		return
	}
	plan.ID = types.StringValue(added.Domain)
	plan.VerificationName, plan.VerificationValue = types.StringValue(added.Name), types.StringValue(added.Value)
	plan.Status, plan.Nameservers = types.StringValue("verifying"), types.ListNull(types.StringType)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if err := applyDomainFolder(ctx, r.client, project, domains, domain, plan.FolderID, types.StringNull()); err != nil {
		apiError(&resp.Diagnostics, "moving the domain to its folder", err)
		return
	}
	if plan.Verify.ValueBool() {
		timeout := 30 * time.Minute
		if known(plan.VerifyTimeout) {
			timeout = time.Duration(plan.VerifyTimeout.ValueInt64()) * time.Minute
		}
		deadline := time.Now().Add(timeout)
		for {
			args := map[string]any{"domain": domain}
			setBool(args, "copy_records", plan.CopyRecords)
			err := r.client.Call(ctx, "domain_verify_hosted", client.Scope(project, domains, args), nil)
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				apiError(&resp.Diagnostics, "verifying the domain (gave up after "+timeout.String()+")", err)
				return
			}
			select {
			case <-ctx.Done():
				apiError(&resp.Diagnostics, "verifying the domain", ctx.Err())
				return
			case <-time.After(20 * time.Second):
			}
		}
	}
	if known(plan.CertificateChoice) {
		if err := applyCertificateChoice(ctx, r.client, project, domains, domain, plan.CertificateChoice, types.StringNull(), plan.CertificateID, types.StringNull()); err != nil {
			apiError(&resp.Diagnostics, "choosing the certificate", err)
			return
		}
	}
	if _, err := r.read(ctx, &plan); err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *hostedDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state hostedDomainModel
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

func (r *hostedDomainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state hostedDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := applyDomainFolder(ctx, r.client, state.ProjectID.ValueString(), state.DomainsID.ValueString(), state.Domain.ValueString(), plan.FolderID, state.FolderID); err != nil {
		apiError(&resp.Diagnostics, "moving the domain", err)
		return
	}
	if err := applyCertificateChoice(ctx, r.client, state.ProjectID.ValueString(), state.DomainsID.ValueString(), state.Domain.ValueString(), plan.CertificateChoice, state.CertificateChoice, plan.CertificateID, state.CertificateID); err != nil {
		apiError(&resp.Diagnostics, "choosing the certificate", err)
		return
	}
	plan.VerificationName, plan.VerificationValue = state.VerificationName, state.VerificationValue
	if _, err := r.read(ctx, &plan); err != nil {
		apiError(&resp.Diagnostics, "reading the domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *hostedDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state hostedDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "domain_remove", client.Scope(state.ProjectID.ValueString(), state.DomainsID.ValueString(), map[string]any{"domain": state.Domain.ValueString()}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "removing the domain", err)
	}
}

func (r *hostedDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "domains_id", "domain")
}
