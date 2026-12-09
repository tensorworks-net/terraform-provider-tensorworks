package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// ---------------------------------------------------------------- tensorworks_file

// maxPutBytes is the largest file file_put takes whole (larger ones need the client-side envelope upload).
const maxPutBytes = 2 << 20

type fileResource struct{ base }

func newFileResource() resource.Resource { return &fileResource{} }

type fileModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	SpaceID       types.String `tfsdk:"space_id"`
	Name          types.String `tfsdk:"name"`
	FolderID      types.String `tfsdk:"folder_id"`
	Content       types.String `tfsdk:"content"`
	ContentBase64 types.String `tfsdk:"content_base64"`
	Size          types.Int64  `tfsdk:"size"`
}

type fileJSON struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	FolderID *string `json:"folder_id"`
	Size     int64   `json:"size"`
}

func (r *fileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_file"
}

func (r *fileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A small file (up to 2 MiB) in a files resource, or an asset of a website (an image, a style sheet). The server encrypts and stores it. " +
			"Its id is the SHA-256 of its content, so changing the content uploads a new version under a new id, the old one kept as an earlier version. Destroying it moves it to the trash (restorable for 30 days).",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, MarkdownDescription: "The SHA-256 of its content.", PlanModifiers: []planmodifier.String{fileIDPlan{}}},
			"project_id": projectIDAttribute(),
			"space_id":   parentAttribute("The files resource, or the website."),
			"name":       schema.StringAttribute{Required: true, MarkdownDescription: "1–255 characters, unique in its folder."},
			"folder_id":  schema.StringAttribute{Optional: true, Validators: []validator.String{hexID}, MarkdownDescription: "The `tensorworks_file_folder` it is in; unset for the top level."},
			"content": schema.StringAttribute{
				Optional: true, Validators: []validator.String{exactlyOneContent{}},
				MarkdownDescription: "Its content as text (UTF-8), such as `file(\"logo.svg\")`. Give this or `content_base64`.",
			},
			"content_base64": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Its content as base64, for binary files, such as `filebase64(\"logo.png\")`.",
			},
			"size": schema.Int64Attribute{Computed: true, MarkdownDescription: "Its size in bytes.", PlanModifiers: []planmodifier.Int64{fileSizePlan{}}},
		},
	}
}

// the content's bytes, from whichever attribute gives it
func (m *fileModel) bytes() ([]byte, error) {
	if known(m.ContentBase64) {
		return base64.StdEncoding.DecodeString(m.ContentBase64.ValueString())
	}
	return []byte(m.Content.ValueString()), nil
}

func contentHash(m *fileModel) (string, error) {
	b, err := m.bytes()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func (r *fileResource) put(ctx context.Context, m *fileModel, replaces string) (*fileJSON, error) {
	b, err := m.bytes()
	if err != nil {
		return nil, errorf("content_base64 is not base64: %w", err)
	}
	if len(b) > maxPutBytes {
		return nil, errorf("the file is %d bytes; at most %d can be uploaded through Terraform", len(b), maxPutBytes)
	}
	args := client.Scope(m.ProjectID.ValueString(), m.SpaceID.ValueString(), map[string]any{"name": m.Name.ValueString(), "content": base64.StdEncoding.EncodeToString(b)})
	if replaces != "" {
		args["replaces"] = replaces
	} else {
		setString(args, "folder_id", m.FolderID)
	}
	var f fileJSON
	return &f, r.client.Call(ctx, "file_put", args, &f)
}

func (r *fileResource) find(ctx context.Context, m *fileModel) (*fileJSON, error) {
	var files []fileJSON
	err := r.client.Call(ctx, "file_list", client.Scope(m.ProjectID.ValueString(), m.SpaceID.ValueString(), nil), &files)
	if client.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(files, func(f fileJSON) bool { return f.ID == m.ID.ValueString() })
	if i < 0 {
		return nil, nil
	}
	return &files[i], nil
}

// placed renames and moves the file to where the plan says, from where it is
func (r *fileResource) placed(ctx context.Context, plan *fileModel, at *fileJSON) error {
	scope := func(more map[string]any) map[string]any {
		return client.Scope(plan.ProjectID.ValueString(), plan.SpaceID.ValueString(), more)
	}
	if at.Name != plan.Name.ValueString() {
		if err := r.client.Call(ctx, "file_rename", scope(map[string]any{"id": at.ID, "name": plan.Name.ValueString()}), nil); err != nil {
			return err
		}
	}
	if !plan.FolderID.Equal(stringOrNull(at.FolderID)) {
		args := scope(map[string]any{"id": at.ID, "folder_id": nil})
		setString(args, "folder_id", plan.FolderID)
		if err := r.client.Call(ctx, "file_move", args, nil); err != nil {
			return err
		}
	}
	return nil
}

func (r *fileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan fileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.put(ctx, &plan, "")
	if err != nil {
		apiError(&resp.Diagnostics, "uploading the file", err)
		return
	}
	plan.ID, plan.Size = types.StringValue(f.ID), types.Int64Value(f.Size)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	// (content already in the resource answers that file, wherever it is and whatever it is called)
	if err := r.placed(ctx, &plan, f); err != nil {
		apiError(&resp.Diagnostics, "placing the file", err)
	}
}

func (r *fileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state fileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, err := r.find(ctx, &state)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the file", err)
		return
	}
	if f == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Name, state.FolderID, state.Size = types.StringValue(f.Name), stringOrNull(f.FolderID), types.Int64Value(f.Size)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *fileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state fileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	at := &fileJSON{ID: state.ID.ValueString(), Name: state.Name.ValueString(), FolderID: state.FolderID.ValueStringPointer(), Size: state.Size.ValueInt64()}
	want, err := contentHash(&plan)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("content_base64"), "Invalid base64", err.Error())
		return
	}
	if want != state.ID.ValueString() {
		// the next version takes the old one's name and folder
		if at, err = r.put(ctx, &plan, state.ID.ValueString()); err != nil {
			apiError(&resp.Diagnostics, "uploading the file’s new version", err)
			return
		}
	}
	plan.ID, plan.Size = types.StringValue(at.ID), types.Int64Value(at.Size)
	if err := r.placed(ctx, &plan, at); err != nil {
		apiError(&resp.Diagnostics, "placing the file", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *fileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state fileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "file_delete", client.Scope(state.ProjectID.ValueString(), state.SpaceID.ValueString(), map[string]any{"id": state.ID.ValueString()}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "deleting the file", err)
	}
}

// import id: project_id/space_id/file_id (its content is not read back: the next apply records the configured
// content, and uploads it only if it is not the file's)
func (r *fileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "space_id", "id")
}

// fileIDPlan plans the id: the configured content's hash when it is known, else unknown.
type fileIDPlan struct{}

func (fileIDPlan) Description(context.Context) string {
	return "the SHA-256 of the configured content"
}
func (p fileIDPlan) MarkdownDescription(ctx context.Context) string { return p.Description(ctx) }
func (fileIDPlan) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var m fileModel
	if diags := req.Plan.Get(ctx, &m); diags.HasError() || m.Content.IsUnknown() || m.ContentBase64.IsUnknown() {
		return
	}
	if sum, err := contentHash(&m); err == nil {
		resp.PlanValue = types.StringValue(sum)
	}
}

// fileSizePlan plans the size: the configured content's length when it is known, else unknown.
type fileSizePlan struct{}

func (fileSizePlan) Description(context.Context) string {
	return "the length of the configured content"
}
func (p fileSizePlan) MarkdownDescription(ctx context.Context) string { return p.Description(ctx) }
func (fileSizePlan) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var m fileModel
	if diags := req.Plan.Get(ctx, &m); diags.HasError() || m.Content.IsUnknown() || m.ContentBase64.IsUnknown() {
		return
	}
	if b, err := m.bytes(); err == nil {
		resp.PlanValue = types.Int64Value(int64(len(b)))
	}
}

// exactlyOneContent checks that one of content and content_base64 is given.
type exactlyOneContent struct{}

func (exactlyOneContent) Description(context.Context) string {
	return "exactly one of content and content_base64"
}
func (v exactlyOneContent) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (exactlyOneContent) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	var other types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("content_base64"), &other)...)
	if req.ConfigValue.IsUnknown() || other.IsUnknown() {
		return
	}
	if req.ConfigValue.IsNull() == other.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path, "Give exactly one of content and content_base64", "A file’s content is given as text (content) or as base64 (content_base64).")
	}
}

// ---------------------------------------------------------------- tensorworks_domain_mail

var mailProviders = []string{"google", "microsoft", "fastmail", "zoho", "icloud", "proton", "tuta", "mailbox-org", "migadu", "purelymail", "titan", "rackspace", "privateemail", "ionos", "yandex", "improvmx", "forwardemail", "simplelogin", "addy"}

type domainMailResource struct{ base }

func newDomainMailResource() resource.Resource { return &domainMailResource{} }

type domainMailModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	DomainsID types.String `tfsdk:"domains_id"`
	Domain    types.String `tfsdk:"domain"`
	Provider  types.String `tfsdk:"provider_id"`
}

func (r *domainMailResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_mail"
}

func (r *domainMailResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Mail for a domain held here, from a mail provider: its MX, SPF and shared DKIM records, which the app keeps (`managed` as `mail:<provider>`), replacing the domain’s MX and SPF records. " +
			"Add per-account DKIM keys as `tensorworks_dns_record`s. Destroying it removes the provider’s records.",
		Attributes: map[string]schema.Attribute{
			"id":          idAttribute("The domain."),
			"project_id":  projectIDAttribute(),
			"domains_id":  parentAttribute("The domains resource."),
			"domain":      domainNameAttribute("The domain, such as `example.com`."),
			"provider_id": schema.StringAttribute{Required: true, Validators: []validator.String{oneOf(mailProviders...)}, MarkdownDescription: "The provider: `" + strings.Join(mailProviders, "`, `") + "`."},
		},
	}
}

func (r *domainMailResource) scope(m *domainMailModel, more map[string]any) map[string]any {
	more["domain"] = m.Domain.ValueString()
	return client.Scope(m.ProjectID.ValueString(), m.DomainsID.ValueString(), more)
}

func (r *domainMailResource) setUp(ctx context.Context, m *domainMailModel) error {
	return r.client.Call(ctx, "domain_set_up_mail", r.scope(m, map[string]any{"provider": m.Provider.ValueString()}), nil)
}

func (r *domainMailResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainMailModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.setUp(ctx, &plan); err != nil {
		apiError(&resp.Diagnostics, "setting up mail", err)
		return
	}
	plan.ID = types.StringValue(plan.Domain.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *domainMailResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainMailModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetDomain(ctx, state.ProjectID.ValueString(), state.DomainsID.ValueString(), state.Domain.ValueString())
	if client.IsNotFound(err) || err == nil && d.Mail == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the domain’s mail", err)
		return
	}
	state.ID, state.Provider = types.StringValue(d.Domain), types.StringValue(*d.Mail)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *domainMailResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainMailModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.setUp(ctx, &plan); err != nil {
		apiError(&resp.Diagnostics, "changing the mail provider", err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *domainMailResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainMailModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Call(ctx, "domain_remove_mail", r.scope(&state, map[string]any{}), nil); err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "removing the mail provider’s records", err)
	}
}

func (r *domainMailResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "domains_id", "domain")
}
