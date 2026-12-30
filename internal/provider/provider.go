// Package provider is the Terraform provider for Tensorworks: projects, every kind of resource in them, and
// how each is set up, through the General API (MCP tools).
package provider

import (
	"context"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

var _ provider.Provider = &tensorworksProvider{}

type tensorworksProvider struct{ version string }

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &tensorworksProvider{version: version} }
}

type providerModel struct {
	AgentToken  types.String `tfsdk:"agent_token"`
	AgentLink   types.String `tfsdk:"agent_link"`
	Endpoint    types.String `tfsdk:"endpoint"`
	AccessToken types.String `tfsdk:"access_token"`
}

func (p *tensorworksProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "tensorworks"
	resp.Version = p.version
}

func (p *tensorworksProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage a Tensorworks organization: projects, boards, chatrooms, files, calendars, websites, domains, its team and its settings. " +
			"The provider works as an agent of yours: it acts on your behalf in one organization, with the access you have there. Connect one in **Account › Connected agents › Connect with a private MCP link** " +
			"as an owner or admin (only full access may create, rename or delete projects and resources, or manage the team) and pass its token as `agent_token`: " +
			"the agent’s link secret with `twa_` in front, or a token it made (`create_token`). The provider never does anything that is billed.",
		Attributes: map[string]schema.Attribute{
			"agent_token": schema.StringAttribute{
				Optional: true, Sensitive: true,
				MarkdownDescription: "The agent’s token (`twa_…`), sent as `Authorization: Bearer` to `endpoint`. It lasts until revoked. Defaults to `TENSORWORKS_AGENT_TOKEN`.",
			},
			"agent_link": schema.StringAttribute{
				Optional: true, Sensitive: true,
				MarkdownDescription: "The agent’s link (`https://tensorworks.net/mcp/a/<secret>`), instead of a token. Prefer `agent_token`, which keeps the secret out of addresses. Defaults to `TENSORWORKS_AGENT_LINK`.",
			},
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The MCP endpoint, used with `agent_token` or `access_token`. Defaults to `TENSORWORKS_ENDPOINT`, then `" + client.DefaultEndpoint + "`.",
			},
			"access_token": schema.StringAttribute{
				Optional: true, Sensitive: true,
				MarkdownDescription: "An OAuth access token for `endpoint`. Access tokens last an hour, so prefer `agent_token`. Defaults to `TENSORWORKS_ACCESS_TOKEN`.",
			},
		},
	}
}

func (p *tensorworksProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pick := func(v types.String, env string) string {
		if !v.IsNull() && !v.IsUnknown() {
			return v.ValueString()
		}
		return os.Getenv(env)
	}
	agentToken := pick(cfg.AgentToken, "TENSORWORKS_AGENT_TOKEN")
	link, endpoint, token := pick(cfg.AgentLink, "TENSORWORKS_AGENT_LINK"), pick(cfg.Endpoint, "TENSORWORKS_ENDPOINT"), pick(cfg.AccessToken, "TENSORWORKS_ACCESS_TOKEN")
	if agentToken != "" {
		if !strings.HasPrefix(agentToken, client.AgentTokenPrefix) {
			resp.Diagnostics.AddAttributeError(path.Root("agent_token"), "Not an agent token", "An agent token starts with "+client.AgentTokenPrefix+" (put it in front of an agent link’s secret).")
			return
		}
		link, token = "", agentToken
	}
	if link == "" && token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("agent_token"), "Missing credentials",
			"Set agent_token (or TENSORWORKS_AGENT_TOKEN) to an agent’s token, agent_link (or TENSORWORKS_AGENT_LINK) to its link, or access_token (or TENSORWORKS_ACCESS_TOKEN) to an OAuth access token.")
		return
	}
	if link != "" {
		endpoint, token = link, ""
	} else if endpoint == "" {
		endpoint = client.DefaultEndpoint
	}
	c := client.New(endpoint, token, "terraform-provider-tensorworks/"+p.version)
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *tensorworksProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newProjectResource,
		newBoardResource, newChatroomResource, newFilesResource, newCalendarResource, newWebsiteResource, newDomainsResource,
		newCalendarEventResource,
		newBoardColumnResource, newBoardFieldResource,
		newFileFolderResource,
		newWebsiteTemplateResource, newWebsiteReleaseResource,
		newHostedDomainResource, newRegisteredDomainResource, newCertificateResource, newDNSRecordResource, newDomainContactResource, newDomainFolderResource, newWebsiteAddressResource, newDomainMailResource,
		newFileResource,
		newRoleResource, newAgentResource, newMemberResource,
		newOrganizationResource, newOrgDomainResource,
	}
}

func (p *tensorworksProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{newWhoamiDataSource, newProjectDataSource, newSpaceDataSource, newPeopleDataSource, newTeamDataSource, newSignInDataSource}
}
