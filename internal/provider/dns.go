package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// ---------------------------------------------------------------- tensorworks_dns_record

type dnsRecordResource struct{ base }

func newDNSRecordResource() resource.Resource { return &dnsRecordResource{} }

type dnsRecordModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	DomainsID types.String `tfsdk:"domains_id"`
	Domain    types.String `tfsdk:"domain"`
	Type      types.String `tfsdk:"type"`
	Name      types.String `tfsdk:"name"`
	Value     types.String `tfsdk:"value"`
	Priority  types.Int64  `tfsdk:"priority"`
	Weight    types.Int64  `tfsdk:"weight"`
	Port      types.Int64  `tfsdk:"port"`
}

func (r *dnsRecordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns_record"
}

func (r *dnsRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	port := []validator.Int64{intBetween{0, 65535}}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A DNS record of a domain held in a domains resource (registered or hosted). Records of a domain using other nameservers are kept but not served.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, MarkdownDescription: "The record id (`domain/id`). Updating a record gives it a new id."},
			"project_id": projectIDAttribute(),
			"domains_id": parentAttribute("The domains resource."),
			"domain":     domainNameAttribute("The domain, such as `example.com`."),
			"type":       schema.StringAttribute{Required: true, Validators: []validator.String{oneOf("A", "AAAA", "CNAME", "MX", "TXT", "SRV")}, MarkdownDescription: "`A`, `AAAA`, `CNAME`, `MX`, `TXT` or `SRV`."},
			"name":       schema.StringAttribute{Required: true, MarkdownDescription: "The name under the domain: `@` (or empty) for the domain itself, `*` for any."},
			"value":      schema.StringAttribute{Required: true, MarkdownDescription: "An IP address (A, AAAA), a host name (CNAME, MX, SRV) or text (TXT)."},
			"priority":   schema.Int64Attribute{Optional: true, Validators: port, MarkdownDescription: "MX and SRV."},
			"weight":     schema.Int64Attribute{Optional: true, Validators: port, MarkdownDescription: "SRV."},
			"port":       schema.Int64Attribute{Optional: true, Validators: port, MarkdownDescription: "SRV."},
		},
	}
}

func relName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "@" {
		return ""
	}
	return s
}

func sameValue(typ, a, b string) bool {
	if typ == "TXT" {
		return strings.Trim(a, `"`) == strings.Trim(b, `"`)
	}
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

func eqInt(a types.Int64, b *int64) bool {
	if a.IsNull() || a.IsUnknown() {
		return b == nil
	}
	return b != nil && *b == a.ValueInt64()
}

// matches reports whether a record of the zone is the one the configuration describes.
func (m *dnsRecordModel) matches(rec client.DNSRecord) bool {
	return rec.Type == m.Type.ValueString() && relName(rec.Name) == relName(m.Name.ValueString()) && sameValue(rec.Type, rec.Value, m.Value.ValueString()) &&
		eqInt(m.Priority, rec.Priority) && eqInt(m.Weight, rec.Weight) && eqInt(m.Port, rec.Port)
}

func (r *dnsRecordResource) args(m *dnsRecordModel) map[string]any {
	args := client.Scope(m.ProjectID.ValueString(), m.DomainsID.ValueString(), map[string]any{
		"domain": m.Domain.ValueString(), "type": m.Type.ValueString(), "name": m.Name.ValueString(), "value": m.Value.ValueString(),
	})
	setInt(args, "priority", m.Priority)
	setInt(args, "weight", m.Weight)
	setInt(args, "port", m.Port)
	return args
}

// write adds or updates the record, taking its id from the answer (an update gives the record a new id).
func (r *dnsRecordResource) write(ctx context.Context, m *dnsRecordModel, tool string, args map[string]any) error {
	var out client.RecordWritten
	if err := r.client.Call(ctx, tool, args, &out); err != nil {
		return err
	}
	if out.Record.ID == "" {
		return errorf("%s answered no record", tool)
	}
	m.ID = types.StringValue(out.Record.ID)
	return nil
}

func (r *dnsRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &plan, "domain_add_dns_record", r.args(&plan)); err != nil {
		apiError(&resp.Diagnostics, "adding the record", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *dnsRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetDomain(ctx, state.ProjectID.ValueString(), state.DomainsID.ValueString(), state.Domain.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the record", err)
		return
	}
	i := slices.IndexFunc(d.Records, func(rec client.DNSRecord) bool { return rec.ID == state.ID.ValueString() })
	if i < 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	rec := d.Records[i]
	// what the configuration says, kept where the zone holds the same thing written differently (@, case, a final dot)
	if !state.matches(rec) {
		state.Type, state.Name, state.Value = types.StringValue(rec.Type), types.StringValue(rec.Name), types.StringValue(rec.Value)
		state.Priority, state.Weight, state.Port = int64OrNull(rec.Priority), int64OrNull(rec.Weight), int64OrNull(rec.Port)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *dnsRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dnsRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := r.args(&plan)
	args["record_id"] = state.ID.ValueString()
	if err := r.write(ctx, &plan, "domain_update_dns_record", args); err != nil {
		apiError(&resp.Diagnostics, "updating the record", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *dnsRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "domain_delete_dns_record", client.Scope(state.ProjectID.ValueString(), state.DomainsID.ValueString(), map[string]any{"domain": state.Domain.ValueString(), "record_id": state.ID.ValueString()}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "deleting the record", err)
	}
}

// import id: project_id/domains_id/domain/record (the record id after the domain, as domain_get lists it)
func (r *dnsRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 4)
	if len(parts) != 4 {
		resp.Diagnostics.AddError("Unexpected import id", "expected project_id/domains_id/domain/record_id, got "+req.ID)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domains_id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), parts[2])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[2]+"/"+parts[3])...)
}

// ---------------------------------------------------------------- tensorworks_domain_contact

type domainContactResource struct{ base }

func newDomainContactResource() resource.Resource { return &domainContactResource{} }

type domainContactModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	DomainsID  types.String `tfsdk:"domains_id"`
	Role       types.String `tfsdk:"role"`
	Domain     types.String `tfsdk:"domain"`
	FirstName  types.String `tfsdk:"first_name"`
	LastName   types.String `tfsdk:"last_name"`
	OrgName    types.String `tfsdk:"org_name"`
	Email      types.String `tfsdk:"email"`
	Phone      types.String `tfsdk:"phone"`
	Address1   types.String `tfsdk:"address1"`
	Address2   types.String `tfsdk:"address2"`
	City       types.String `tfsdk:"city"`
	State      types.String `tfsdk:"state"`
	PostalCode types.String `tfsdk:"postal_code"`
	Country    types.String `tfsdk:"country"`
}

func (r *domainContactResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_contact"
}

func (r *domainContactResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	req := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, MarkdownDescription: d}
	}
	opt := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, MarkdownDescription: d}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A contact domains are registered to. Without `domain`, the domains resource’s: what domains registered from then on are registered to (`admin`, `tech` and `billing` follow `owner` until given their own). " +
			"With `domain`, that domain’s own, given to the registrar at once. Destroying it makes the role follow again (the registrant, or the resource’s contact).",
		Attributes: map[string]schema.Attribute{
			"id":          idAttribute("`role`, or `domain/role`."),
			"project_id":  projectIDAttribute(),
			"domains_id":  parentAttribute("The domains resource."),
			"role":        schema.StringAttribute{Required: true, Validators: []validator.String{oneOf("owner", "admin", "tech", "billing")}, PlanModifiers: requiresReplaceString, MarkdownDescription: "`owner` (the registrant), `admin`, `tech` or `billing`."},
			"domain":      schema.StringAttribute{Optional: true, PlanModifiers: requiresReplaceString, MarkdownDescription: "A domain of the resource, for its own contact."},
			"first_name":  req("First name."),
			"last_name":   req("Last name."),
			"org_name":    opt("Organization."),
			"email":       req("Email address."),
			"phone":       req("Phone with its country code, such as `+1.9195550123`."),
			"address1":    req("Street address."),
			"address2":    opt("Second address line."),
			"city":        req("City."),
			"state":       opt("State or province."),
			"postal_code": req("Postal code."),
			"country":     schema.StringAttribute{Required: true, Validators: []validator.String{stringValidator{pattern: "^[A-Z]{2}$", what: "two capital letters"}}, MarkdownDescription: "Two-letter country code, such as `US`."},
		},
	}
}

func (m *domainContactModel) contact() client.Contact {
	v := func(s types.String) string { return s.ValueString() }
	return client.Contact{FirstName: v(m.FirstName), LastName: v(m.LastName), OrgName: v(m.OrgName), Email: v(m.Email), Phone: v(m.Phone), Address1: v(m.Address1), Address2: v(m.Address2), City: v(m.City), State: v(m.State), PostalCode: v(m.PostalCode), Country: v(m.Country)}
}

func (r *domainContactResource) save(ctx context.Context, m *domainContactModel, contact *client.Contact) error {
	args := client.Scope(m.ProjectID.ValueString(), m.DomainsID.ValueString(), map[string]any{"role": m.Role.ValueString(), "contact": contact})
	if contact == nil {
		args["contact"] = nil
	}
	setString(args, "domain", m.Domain)
	return r.client.Call(ctx, "domain_save_contact", args, nil)
}

func (r *domainContactResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainContactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := plan.contact()
	if err := r.save(ctx, &plan, &c); err != nil {
		apiError(&resp.Diagnostics, "saving the contact", err)
		return
	}
	plan.ID = types.StringValue(plan.Role.ValueString())
	if known(plan.Domain) {
		plan.ID = types.StringValue(plan.Domain.ValueString() + "/" + plan.Role.ValueString())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *domainContactResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainContactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var contacts map[string]*client.ContactRole
	var err error
	if known(state.Domain) {
		var d struct {
			Contacts map[string]*client.ContactRole `json:"contacts"`
		}
		err = r.client.Call(ctx, "domain_get", client.Scope(state.ProjectID.ValueString(), state.DomainsID.ValueString(), map[string]any{"domain": state.Domain.ValueString()}), &d)
		contacts = d.Contacts
	} else {
		var l *client.DomainList
		l, err = r.client.ListDomains(ctx, state.ProjectID.ValueString(), state.DomainsID.ValueString())
		if l != nil {
			contacts = l.Contacts
		}
	}
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the contact", err)
		return
	}
	role := contacts[state.Role.ValueString()]
	// a role that follows another is no contact of its own (the resource's owner is its own whenever it is set)
	if role == nil || role.Contact == nil || (!role.Own && !(state.Role.ValueString() == "owner" && !known(state.Domain))) {
		resp.State.RemoveResource(ctx)
		return
	}
	c := role.Contact
	s, o := types.StringValue, emptyAsNull
	state.FirstName, state.LastName, state.OrgName, state.Email, state.Phone = s(c.FirstName), s(c.LastName), o(c.OrgName), s(c.Email), s(c.Phone)
	state.Address1, state.Address2, state.City, state.State, state.PostalCode, state.Country = s(c.Address1), o(c.Address2), s(c.City), o(c.State), s(c.PostalCode), s(c.Country)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *domainContactResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainContactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	c := plan.contact()
	if err := r.save(ctx, &plan, &c); err != nil {
		apiError(&resp.Diagnostics, "saving the contact", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *domainContactResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainContactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// the resource's registrant can't be taken away, only replaced
	if state.Role.ValueString() == "owner" && !known(state.Domain) {
		resp.Diagnostics.AddWarning("Registrant kept", "A domains resource always keeps its registrant (owner contact), so it stays as it is. Terraform no longer manages it.")
		return
	}
	if err := r.save(ctx, &state, nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "clearing the contact", err)
	}
}

// ---------------------------------------------------------------- tensorworks_website_address

type websiteAddressResource struct{ base }

func newWebsiteAddressResource() resource.Resource { return &websiteAddressResource{} }

type websiteAddressModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	DomainsID      types.String `tfsdk:"domains_id"`
	Host           types.String `tfsdk:"host"`
	WebsiteID      types.String `tfsdk:"website_id"`
	ReplaceRecords types.Bool   `tfsdk:"replace_records"`
	Domain         types.String `tfsdk:"domain"`
}

func (r *websiteAddressResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_website_address"
}

func (r *websiteAddressResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Serves a website at an address of a domain held here (`www.example.com`, or the domain itself): the app keeps its DNS records and adds the address to the website, verified. " +
			"Needs an agent with full access. Destroying it disconnects the address: its records are deleted and the website no longer answers there.",
		Attributes: map[string]schema.Attribute{
			"id":              idAttribute("The address."),
			"project_id":      parentAttribute("The project of the domains resource."),
			"domains_id":      parentAttribute("The domains resource holding the domain."),
			"host":            domainNameAttribute("The address, such as `www.example.com`."),
			"website_id":      parentAttribute("The website (of any project of the organization)."),
			"replace_records": schema.BoolAttribute{Optional: true, MarkdownDescription: "Delete records of the address that are in the way, instead of failing."},
			"domain": schema.StringAttribute{
				Computed: true, MarkdownDescription: "The domain the address is under.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// the managed records that serve the website at the host (all of them: an apex has several A records)
func (r *websiteAddressResource) records(ctx context.Context, m *websiteAddressModel) (string, []client.DNSRecord, error) {
	host := strings.ToLower(m.Host.ValueString())
	l, err := r.client.ListDomains(ctx, m.ProjectID.ValueString(), m.DomainsID.ValueString())
	if err != nil {
		return "", nil, err
	}
	domain := ""
	for _, d := range l.Domains {
		if (host == d.Domain || strings.HasSuffix(host, "."+d.Domain)) && len(d.Domain) > len(domain) {
			domain = d.Domain
		}
	}
	if domain == "" {
		return "", nil, nil
	}
	d, err := r.client.GetDomain(ctx, m.ProjectID.ValueString(), m.DomainsID.ValueString(), domain)
	if err != nil {
		return "", nil, err
	}
	name := strings.TrimSuffix(strings.TrimSuffix(host, domain), ".")
	var out []client.DNSRecord
	for _, rec := range d.Records {
		if rec.Managed != nil && *rec.Managed == "website:"+m.WebsiteID.ValueString() && relName(rec.Name) == name {
			out = append(out, rec)
		}
	}
	return domain, out, nil
}

func (r *websiteAddressResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan websiteAddressModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := client.Scope(plan.ProjectID.ValueString(), plan.DomainsID.ValueString(), map[string]any{"host": plan.Host.ValueString(), "website_id": plan.WebsiteID.ValueString()})
	setBool(args, "replace_records", plan.ReplaceRecords)
	if err := r.client.Call(ctx, "domain_connect_website", args, nil); err != nil {
		apiError(&resp.Diagnostics, "connecting the website", err)
		return
	}
	domain, _, err := r.records(ctx, &plan)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the address", err)
		return
	}
	plan.ID, plan.Domain = types.StringValue(strings.ToLower(plan.Host.ValueString())), types.StringValue(domain)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *websiteAddressResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state websiteAddressModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	domain, recs, err := r.records(ctx, &state)
	if client.IsNotFound(err) || err == nil && len(recs) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the address", err)
		return
	}
	state.ID, state.Domain = types.StringValue(strings.ToLower(state.Host.ValueString())), types.StringValue(domain)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *websiteAddressResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state websiteAddressModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	plan.ID, plan.Domain = state.ID, state.Domain
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *websiteAddressResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state websiteAddressModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "domain_disconnect_website", client.Scope(state.ProjectID.ValueString(), state.DomainsID.ValueString(), map[string]any{"host": state.Host.ValueString()}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "disconnecting the address", err)
	}
}

func (r *websiteAddressResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "domains_id", "website_id", "host")
}

// import id: project_id/domains_id/role for the resource's contact, or project_id/domains_id/domain/role for a domain's own
func (r *domainContactResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 3 && len(parts) != 4 {
		resp.Diagnostics.AddError("Unexpected import id", "expected project_id/domains_id/role or project_id/domains_id/domain/role, got "+req.ID)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domains_id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("role"), parts[len(parts)-1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strings.Join(parts[2:], "/"))...)
	if len(parts) == 4 {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("domain"), parts[2])...)
	}
}
