# Terraform provider for Tensorworks

`terraform-provider-tensorworks` manages a Tensorworks organization as code: projects, the resources in them (boards, chatrooms, files, calendars, websites, domains) and how each one is set up, the team’s roles and access, and the organization’s settings. Phone numbers, CRMs and dashboards aren’t covered yet; they come once they’re available to every organization.

It talks to the [General API](https://tensorworks.net/docs/api/general), the MCP server at `/mcp`. Each call is a stateless JSON-RPC `tools/call` POST (`internal/client`). The API is the only contract: the provider does nothing the API doesn’t offer.

Written in Go with [terraform-plugin-framework](https://developer.hashicorp.com/terraform/plugin/framework) (protocol 6). It runs under Terraform 1.0+ and OpenTofu, and is listed on both the [Terraform Registry](https://registry.terraform.io/providers/tensorworks-net/tensorworks/latest) and the [OpenTofu Registry](https://search.opentofu.org/provider/tensorworks-net/tensorworks/latest) as `tensorworks-net/tensorworks`, so the same `source` works with `terraform init` and `tofu init`.

## Credentials

The provider works as an **agent** of yours. It acts on your behalf in one organization with the access you have there, and what it does carries your name, with the agent tagged as co-author. As an owner or admin, open **Account › Connected agents**, choose **Connect with a private MCP link**, name it, pick the organization and copy the link. Only full access can create, rename or delete projects and resources, or manage the team and the organization’s settings, and an owner’s or admin’s agent has it.

The agent’s access follows yours: if you lose access or leave the organization, Terraform does too. For an organization several people manage, connect it from an account that will stay.

Its token is the secret at the end of the link with `twa_` in front: `https://tensorworks.net/mcp/a/<secret>` becomes `twa_<secret>`. The agent can also make tokens of its own with the `create_token` tool, which is how to rotate one without connecting a new agent.

```hcl
provider "tensorworks" {}   # reads TENSORWORKS_AGENT_TOKEN
```

| Setting | Environment | |
|---|---|---|
| `agent_token` | `TENSORWORKS_AGENT_TOKEN` | The agent’s token, `twa_…`, sent as `Authorization: Bearer`. It lasts until revoked. Keep it in a secret store. |
| `agent_link` | `TENSORWORKS_AGENT_LINK` | The agent’s link instead. The secret is then in the address, where proxies and logs may record it, so prefer the token. |
| `access_token` | `TENSORWORKS_ACCESS_TOKEN` | An OAuth access token instead. These last an hour, so this suits a wrapper that refreshes them. |
| `endpoint` | `TENSORWORKS_ENDPOINT` | The MCP endpoint used with a token. Defaults to `https://tensorworks.net/mcp`. |

## What it manages

| Resource | What it is | Destroying it |
|---|---|---|
| `tensorworks_project` | Project or subproject | Archives it, or deletes it with `on_destroy = "delete"` |
| `tensorworks_board` | Board, with the columns it starts with, mode, sprint length, sprint noun, card prefix, backlog column | Archives or deletes it |
| `tensorworks_board_column` | Column: name, place (`before_column_id`), done, WIP limit, hiding, forwarding. `adopt_column_id` takes over one of the board’s starting columns | Deletes it (it must be empty) |
| `tensorworks_board_field` | Card field, built-in or custom, with select options and place (`before_key`) | Removes it |
| `tensorworks_chatroom` | Chatroom | Archives or deletes it |
| `tensorworks_files` | Files resource | Archives or deletes it |
| `tensorworks_file_folder` | Folder in a files resource (or a board’s, chatroom’s or website’s files) | Deletes it |
| `tensorworks_file` | A file of up to 2 MiB, from `content` or `content_base64`, in a files resource or a website’s assets | Moves it to the trash |
| `tensorworks_calendar` | Calendar, with color, time zone, week start | Archives or deletes it |
| `tensorworks_calendar_event` | Event, usually a repeating one (a standup): times, `recurrence` as an RRULE, reminders, guests | Deletes every occurrence |
| `tensorworks_website` | Website | Archives or deletes it |
| `tensorworks_website_template` | Page, layout, snippet or data template. One with the kind and name of an existing template takes it over | Deletes it |
| `tensorworks_website_release` | Publishes the website, and publishes again when `triggers` change | Nothing |
| `tensorworks_domains` | Domains resource | Archives or deletes it (only once it holds no domains) |
| `tensorworks_domain_contact` | Registrant/admin/tech/billing contact, for the resource or for one domain | Makes the role follow again (the resource’s registrant is kept) |
| `tensorworks_domain_folder` | Folder grouping domains | Deletes it |
| `tensorworks_hosted_domain` | DNS hosting for a domain registered elsewhere. `verify = true` waits for the TXT record; `copy_records = false` skips copying its current records; `certificate_choice` | Deletes its zone |
| `tensorworks_registered_domain` | Settings of a domain registered in the app: lock, WHOIS privacy, nameservers, folder, certificate choice, and renewal (off only). Never registers anything | Nothing |
| `tensorworks_certificate` | A free Let’s Encrypt certificate for a name (waits until issued), or your own uploaded with its key | Removes it |
| `tensorworks_dns_record` | A, AAAA, CNAME, MX, TXT, SRV record | Deletes it |
| `tensorworks_domain_mail` | A mail provider’s MX, SPF and DKIM records on a domain | Removes those records |
| `tensorworks_website_address` | Serves a website at `www.example.com` (or the apex) | Disconnects it |
| `tensorworks_role` | A role: grants, limits, abilities | Deletes it |
| `tensorworks_agent` | Deprecated. An agent made with version 0.1, whose `token` and `link` stay readable. It can’t be created or changed anymore: agents belong to the people who connect them, under **Account › Connected agents** | Nothing: disconnect it in the app |
| `tensorworks_member` | The access (and admin standing) of a person already on the team. It never invites | Nothing, unless `remove_on_destroy` |
| `tensorworks_organization` | The organization’s name, maximum file size, ways of adding people, branding colors and logo (Enterprise) | Nothing |
| `tensorworks_org_domain` | An email domain of the organization (Enterprise), verified by TXT record | Removes it |

| Data source | |
|---|---|
| `tensorworks_whoami` | The agent, the person it acts for, its organization (whose id is also the Home project’s), whether its access is full |
| `tensorworks_project` | A project by id or name (`"Home"` for the organization’s Home) |
| `tensorworks_space` | A resource of a project by id, or by kind and name, for one Terraform did not create |
| `tensorworks_people` | The people a resource is open to, with `by_email` |
| `tensorworks_sign_in` | Single sign-on connections and synced directories (Enterprise), read only |
| `tensorworks_team` | The organization’s people, with `by_email` (the id `tensorworks_member` takes) |

Every resource but the release and the deprecated agent can be imported. Ids are the parts of the path, joined by `/`:

```sh
terraform import tensorworks_board.roadmap        <project_id>/<board_id>
terraform import tensorworks_board_column.done    <project_id>/<board_id>/<column_id>
terraform import tensorworks_board_field.platform <project_id>/<board_id>/<field key>
terraform import tensorworks_hosted_domain.x      <project_id>/<domains_id>/example.com
terraform import tensorworks_dns_record.app       <project_id>/<domains_id>/example.com/<record id after the domain>
terraform import tensorworks_domain_contact.owner <project_id>/<domains_id>/owner      # or .../example.com/owner
terraform import tensorworks_domain_mail.mail     <project_id>/<domains_id>/example.com
terraform import tensorworks_registered_domain.x  <project_id>/<domains_id>/example.com
terraform import tensorworks_certificate.api      <project_id>/<domains_id>/<certificate id>    # an uploaded one: give its PEMs, which are recorded, not uploaded again
terraform import tensorworks_calendar_event.daily <project_id>/<calendar_id>/<event id>
terraform import tensorworks_file.logo            <project_id>/<space_id>/<sha256>     # give its content: nothing is uploaded when it matches
terraform import tensorworks_role.readers         <role_id>
terraform import tensorworks_member.dana          <person id>
terraform import tensorworks_organization.org     <organization id>
terraform import tensorworks_org_domain.corp      example.com
```

[examples/complete/main.tf](examples/complete/main.tf) uses one of everything.

### Behaviour worth knowing

- **Archive or delete.** Destroying a project or resource archives it by default, so it can be restored in the app. With `on_destroy = "delete"` it is archived and then deleted for good. A project is deleted only once it holds nothing, so set `on_destroy = "delete"` on what is in it too. A website still serving an address, or a domains resource still holding domains, is not deleted.
- **Nothing is charged for.** The provider never registers, renews or transfers a domain, buys a certificate, turns on auto-renew (`tensorworks_registered_domain` only turns it off), or invites people (people who join are billed as seats). The client refuses those calls before sending them (`client.charges`), so no plan can bill the organization. Register domains and invite people in the app; Terraform can then manage them.
- **Changes made in the app between plan and apply.** Reads keep the version of each project, resource, board, column, field and the organization, and writes send it. If someone changed the thing after the plan was made, the apply stops with a conflict instead of overwriting their change. Plan again to see it.
- **Order.** A column with `before_column_id`, or a field with `before_key`, stays in that place: one moved in the app is moved back. Without them, new columns and fields go at the end.
- **Retries.** Every write is sent with an idempotency key, so a write that timed out is sent again safely. A `429` is retried after the wait it names.
- **Ids that change.** Renaming a website template, renaming or moving a file folder, updating a DNS record and changing a file’s content each give it a new id. The provider follows the change; anything referencing the old id is updated on the same apply.
- **Settings left out are left alone.** Optional settings (board mode, sprint length, calendar color, the organization’s name) are read back and kept as they are unless the configuration sets them.
- **Secrets in state.** The `token` and `link` of a `tensorworks_agent` made with version 0.1 stay in Terraform’s state, and so does the private key of an uploaded `tensorworks_certificate`. Protect the state as you would them.

## Using it from Pulumi

Pulumi can run this provider as it is, through its [Any Terraform Provider](https://www.pulumi.com/registry/packages/terraform-provider/) package, so there is no separate Pulumi package to install. It needs Pulumi 3.147.0 or newer. In a Pulumi project, run:

```sh
pulumi package add terraform-provider registry.terraform.io/tensorworks-net/tensorworks
```

That generates an SDK for the project’s language and records the package in `Pulumi.yaml`. The same resources then exist under Pulumi’s names. `tensorworks_board_column` becomes `tensorworks.BoardColumn`, `project_id` becomes `projectId`, and a data source such as `tensorworks_whoami` becomes the function `getWhoami`.

```typescript
import * as pulumi from "@pulumi/pulumi";
import * as tensorworks from "@pulumi/tensorworks";

const launch = new tensorworks.Project("launch", { name: "Launch" });

const plan = new tensorworks.Board("plan", {
  projectId: launch.id,
  name: "Plan",
  columns: [{ name: "Ideas" }, { name: "Doing" }, { name: "Shipped", done: true }],
});

// a role that opens the project and what is in it
const crew = new tensorworks.Role("crew", {
  name: "Launch crew",
  grants: [pulumi.interpolate`${launch.id}/all`],
});

export const crewRole = crew.id;
```

The provider reads `TENSORWORKS_AGENT_TOKEN` under Pulumi as it does under Terraform. To keep the token in the stack’s configuration instead:

```sh
pulumi config set --secret tensorworks:agentToken twa_<secret>
```

Pulumi’s configuration keys are camelCase (`agentToken`, `agentLink`, `accessToken`, `endpoint`). A key written the Terraform way, such as `tensorworks:agent_token`, is ignored without a warning, and the provider then reports that no credentials are set.

Import ids are the same as Terraform’s, listed above:

```sh
pulumi import tensorworks:index/board:Board plan <project_id>/<board_id>
```

Everything under “Behaviour worth knowing” holds under Pulumi too, including that nothing is charged for. Version 0.1.1 was run this way with Pulumi 3.279 in YAML and TypeScript programs: creating, updating, putting back a change made in the app, importing and destroying.

## Developing

```sh
make test         # unit tests: schemas, the client against a fake MCP endpoint
make dev-config   # builds, writes dev.tfrc; export TF_CLI_CONFIG_FILE as it prints
```

With `TF_CLI_CONFIG_FILE` set, `terraform plan/apply` in any directory uses this build, with no `terraform init`.

To run against another server, such as a local development one, set `endpoint` (or `TENSORWORKS_ENDPOINT`) to its `/mcp` address and give a token for an agent there.

Acceptance tests (`terraform-plugin-testing`) aren’t written yet. They need an agent token for a throwaway organization in CI.

### Layout

```
main.go                       provider server (registry address tensorworks-net/tensorworks)
internal/client/client.go     JSON-RPC over HTTPS, error codes, idempotency keys and retries, the billing guard
internal/client/api.go        the shapes tools answer
internal/provider/provider.go provider config and the resource list
internal/provider/space.go    one generic resource for every kind of project resource
internal/provider/*.go        the other resources, by area
```

### Publishing

The provider is published from `github.com/tensorworks-net/terraform-provider-tensorworks` to the Terraform Registry and the OpenTofu Registry as `tensorworks-net/tensorworks`. Both pick up a new release by themselves: the Terraform Registry through its webhook on the repo, the OpenTofu Registry when it next scans the repo's releases.

- `make docs` regenerates `docs/` (what the registry shows) from the schemas and `examples/` (`provider/`, and a `resource.tf` and `import.sh` per resource, a `data-source.tf` per data source). Each example names its block `example` and refers to other types’ `example`, so all of them together are one configuration that `terraform validate` checks. The Test workflow fails when a schema changed and `docs/` wasn't regenerated.
- Pushing a tag such as `v0.1.0` runs the Release workflow. Goreleaser builds a zip per platform, writes the `SHA256SUMS` and the registry manifest (`terraform-registry-manifest.json`, protocol 6), and signs the sums. The registry finds the release through its webhook on the repo.
- The release key is RSA 4096, `Tensorworks Releases <releases@tensorworks.net>`, fingerprint `025ED1F81FD570331A5854801AC3BE7F64107285`, and it expires on 2028-12-05. The registry holds its public half under the `tensorworks-net` namespace. The repo's Actions secrets hold the private key (`GPG_PRIVATE_KEY`) and its passphrase (`PASSPHRASE`).
- To extend the key: `gpg --quick-set-expire 025ED1F81FD570331A5854801AC3BE7F64107285 2y`. Then upload the public key to both registries again (HCP Terraform › Registry › Public namespaces, and the “Submit new Provider Signing Key” issue form on opentofu/registry) and update `GPG_PRIVATE_KEY`.
