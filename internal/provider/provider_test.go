package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// Every schema must be one the framework accepts, and every type name distinct; these fail at plan time otherwise.
func TestSchemas(t *testing.T) {
	ctx := context.Background()
	p := New("test")()
	seen := map[string]bool{}
	for _, newResource := range p.Resources(ctx) {
		r := newResource()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "tensorworks"}, &meta)
		if seen[meta.TypeName] {
			t.Errorf("%s registered twice", meta.TypeName)
		}
		seen[meta.TypeName] = true
		var resp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("%s: %v", meta.TypeName, resp.Diagnostics)
		}
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s: %v", meta.TypeName, diags)
		}
		// (a release is made anew each time, and an agent can only be kept from version 0.1's state)
		if _, ok := r.(resource.ResourceWithImportState); !ok && meta.TypeName != "tensorworks_website_release" && meta.TypeName != "tensorworks_agent" {
			t.Errorf("%s cannot be imported", meta.TypeName)
		}
	}
	for _, newDataSource := range p.DataSources(ctx) {
		d := newDataSource()
		var meta datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "tensorworks"}, &meta)
		var resp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &resp)
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s: %v", meta.TypeName, diags)
		}
	}
}

// tensorworks_member takes a person's id as tensorworks_team gives it (64 hex characters), and refuses their account's (32).
func TestMemberTakesTheTeamsIDs(t *testing.T) {
	ctx := context.Background()
	var resp resource.SchemaResponse
	newMemberResource().Schema(ctx, resource.SchemaRequest{}, &resp)
	id := resp.Schema.Attributes["collaborator_id"].(schema.StringAttribute)
	for value, ok := range map[string]bool{strings.Repeat("0a", 32): true, strings.Repeat("0a", 16): false} {
		var got validator.StringResponse
		for _, v := range id.Validators {
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &got)
		}
		if got.Diagnostics.HasError() == ok {
			t.Errorf("an id of %d characters: %v", len(value), got.Diagnostics)
		}
	}
}

// The provider server answers its whole schema, as Terraform first asks it.
func TestProviderServer(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Errorf("%s: %s", d.Summary, d.Detail)
		}
	}
	if len(resp.ResourceSchemas) != 27 || len(resp.DataSourceSchemas) != 6 {
		t.Errorf("got %d resources and %d data sources", len(resp.ResourceSchemas), len(resp.DataSourceSchemas))
	}
}
