package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// base is what every resource and data source holds: the API client the provider configured.
type base struct{ client *client.Client }

func (b *base) configure(data any, diags *diag.Diagnostics) {
	if data == nil {
		return // the provider is not configured yet (validation)
	}
	c, ok := data.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("expected *client.Client, got %T", data))
		return
	}
	b.client = c
}

func (b *base) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	b.configure(req.ProviderData, &resp.Diagnostics)
}

type dsBase struct{ base }

func (b *dsBase) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	b.configure(req.ProviderData, &resp.Diagnostics)
}

func apiError(diags *diag.Diagnostics, what string, err error) {
	diags.AddError("Tensorworks: "+what, err.Error())
}

// Schema pieces shared by many resources.

var hexID = stringValidator{pattern: "^[0-9a-f]{32}$", what: "32 lowercase hex characters"}

// memberID is how the team names a person: the SHA-256 of their address, not the id of their account (which tensorworks_people gives).
var memberID = stringValidator{pattern: "^[0-9a-f]{64}$", what: "an id from the tensorworks_team data source (64 lowercase hex characters)"}

func idAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
}

// an id that names where something lives: changing it makes a new one
func parentAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{Required: true, MarkdownDescription: description, Validators: []validator.String{hexID}, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
}

func projectIDAttribute() schema.StringAttribute {
	return parentAttribute("The project it belongs to (an organization’s Home is the project whose id is the organization’s).")
}

// Values between Terraform and the API.

func stringOrNull(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// an empty string reads as null, for optional settings the API answers as "" when unset
func emptyAsNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

func int64OrNull(n *int64) types.Int64 {
	if n == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*n)
}

func known(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

// set puts a setting into a tool's arguments when the configuration gives it.
func setString(args map[string]any, key string, v types.String) {
	if known(v) {
		args[key] = v.ValueString()
	}
}

func setBool(args map[string]any, key string, v types.Bool) {
	if known(v) {
		args[key] = v.ValueBool()
	}
}

func setInt(args map[string]any, key string, v types.Int64) {
	if known(v) {
		args[key] = v.ValueInt64()
	}
}

// setNullableInt sends a configured number, or null (the option off) when the configuration leaves it out but
// the state held one: Terraform owns the setting once it was set.
func setNullableInt(args map[string]any, key string, plan, prior types.Int64) {
	if known(plan) {
		args[key] = plan.ValueInt64()
	} else if plan.IsNull() && known(prior) {
		args[key] = nil
	}
}

func setNullableString(args map[string]any, key string, plan, prior types.String) {
	if known(plan) {
		args[key] = plan.ValueString()
	} else if plan.IsNull() && known(prior) {
		args[key] = nil
	}
}

func stringSet(ctx context.Context, v types.Set, diags *diag.Diagnostics) []string {
	if !known(v) {
		return nil
	}
	var out []string
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

func listOf(values []string) types.List {
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	return types.ListValueMust(types.StringType, elems)
}

func setOf(values []string) types.Set {
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	return types.SetValueMust(types.StringType, elems)
}

// importParts splits an import id of the form a/b/c into exactly n parts and writes them to the given attributes.
func importParts(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, attrs ...string) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != len(attrs) {
		resp.Diagnostics.AddError("Unexpected import id", fmt.Sprintf("expected %s, got %q", strings.Join(attrs, "/"), req.ID))
		return
	}
	for i, a := range attrs {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(a), parts[i])...)
	}
}

var requiresReplaceString = []planmodifier.String{stringplanmodifier.RequiresReplace()}

// Versions: what reads answered of the things a resource manages, kept in its private state by name, which its
// writes send as if_version. A write is then refused (conflict) if someone changed the thing in the app between
// Terraform's refresh and its apply, instead of silently overwriting their change.
type versions map[string]string

type privateGetter interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
}

type privateSetter interface {
	SetKey(context.Context, string, []byte) diag.Diagnostics
}

func loadVersions(ctx context.Context, p privateGetter) versions {
	v := versions{}
	if p == nil {
		return v
	}
	if b, _ := p.GetKey(ctx, "versions"); len(b) > 0 {
		_ = json.Unmarshal(b, &v)
	}
	return v
}

func (v versions) save(ctx context.Context, p privateSetter) diag.Diagnostics {
	b, _ := json.Marshal(v)
	return p.SetKey(ctx, "versions", b)
}

// guard adds if_version to a write's arguments when a read gave one.
func (v versions) guard(args map[string]any, key string) map[string]any {
	if s := v[key]; s != "" {
		args["if_version"] = s
	}
	return args
}

// keep records the version a read or write answered (none from a server that sends none).
func (v versions) keep(key, version string) {
	if version != "" {
		v[key] = version
	} else {
		delete(v, key)
	}
}

// on_destroy: what destroying a project or resource does. Archiving keeps it (restorable in the app); deleting
// archives it, then deletes it for good.
const (
	destroyArchive = "archive"
	destroyDelete  = "delete"
)

func onDestroyAttribute(what string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional: true, Computed: true, Default: stringdefault.StaticString(destroyArchive), Validators: []validator.String{oneOf(destroyArchive, destroyDelete)},
		MarkdownDescription: "What destroying it does: `archive` (the default) keeps it archived, restorable in the app; `delete` archives it and then deletes it for good, with everything in it" + what + ".",
	}
}

// importOnDestroy gives an imported project or resource the default on_destroy, as one Terraform created has it.
// It is a setting of Terraform's own that no read answers, so without this the first plan after an import would
// show it being set.
func importOnDestroy(ctx context.Context, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("on_destroy"), destroyArchive)...)
}

// replaceOnceKnown replaces the resource when the attribute changes from a value the state holds. An imported
// resource holds none (no read answers it), so the first value the configuration gives is recorded without
// replacing what was imported.
var replaceOnceKnown = []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
	func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !req.StateValue.IsNull()
	},
	"Replaces the resource when this changes, except to record it for one that was imported.",
	"Replaces the resource when this changes, except to record it for one that was imported.",
)}
