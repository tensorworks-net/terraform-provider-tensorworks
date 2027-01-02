## 0.2.1 (unreleased)

- `tensorworks_member`: `collaborator_id` takes the id that the `tensorworks_team` data source gives. Every one of them was refused as invalid, so the resource could not be used.
- A tool that the endpoint doesn't offer (one outside an address's `?toolsets=`, for example) is reported as an error. A resource used to be taken for gone, dropped from the state and created again.

## 0.2.0 (December 30, 2026)

Agents now belong to the person who connects them, and work on that person's behalf. Tensorworks no longer has agents of an organization's own, so its API can't create, change or remove one, and neither can this provider.

- `tensorworks_agent` is deprecated. An agent made with version 0.1 keeps working, stays in the state as it is, and its `token` and `link` can still be read. Creating or changing one is an error that says where agents are connected now: **Account › Connected agents › Connect with a private MCP link**. Destroying one only takes it out of the state, with a warning: the organization's owner can disconnect it in the app. It can no longer be imported.
- `tensorworks_team`: `agents_by_name` is deprecated and always empty, and `members` lists people only.
- `tensorworks_member` and `tensorworks_role` are for people only.
- `tensorworks_whoami` has `user_id`, the account the agent acts for.
- The setup steps in the documentation follow the app's: the provider's token comes from an agent of yours, whose access follows your own.
- The complete example can be destroyed in one go: its website is deleted along with the project it is in.

**Upgrading:** nothing to do unless you have a `tensorworks_agent`. Then leave its configuration as it is for as long as you use its token. Once you don't, take it out with a `removed` block or `terraform state rm`.

## 0.1.2 (December 9, 2026)

Importing:
- A guide, [Importing what you already have](https://registry.terraform.io/providers/tensorworks-net/tensorworks/latest/docs/guides/importing): import a project and a board, let Terraform write the matching configuration, and confirm with `terraform plan -detailed-exitcode` that nothing changes.
- An imported project, board, chatroom, files, calendar, website or domains resource has `on_destroy = "archive"`, the default. The first plan after an import used to show it being set.
- `tensorworks_board_column`: setting `adopt_column_id` to an imported column's own id no longer replaces the column.
- `tensorworks_certificate`: an imported uploaded certificate is no longer replaced. Its `certificate_pem` and `private_key_pem` are recorded from the configuration.

Examples pin the provider version (`~> 0.1`).

## 0.1.1 (December 6, 2026)

Documentation only:
- A getting-started guide, from signing up to a first `terraform apply`.
- A fuller provider page, with how to create the agent and its token.
- Contributing and security guides in the repository.

## 0.1.0 (December 6, 2026)

The first release.

Resources:
- **Projects and resources:** `tensorworks_project`, `tensorworks_board`, `tensorworks_chatroom`, `tensorworks_files`, `tensorworks_calendar`, `tensorworks_website` and `tensorworks_domains`. Destroying one archives it, or deletes it with `on_destroy = "delete"`.
- **Boards:** `tensorworks_board_column` and `tensorworks_board_field`.
- **Files:** `tensorworks_file_folder` and `tensorworks_file`, for files of up to 2 MiB.
- **Calendars:** `tensorworks_calendar_event`, including repeating events.
- **Websites:** `tensorworks_website_template` and `tensorworks_website_release`.
- **Domains:** `tensorworks_domain_folder`, `tensorworks_domain_contact`, `tensorworks_hosted_domain`, `tensorworks_registered_domain` (domains registered in the app), `tensorworks_dns_record`, `tensorworks_domain_mail`, `tensorworks_certificate` (Let’s Encrypt or uploaded) and `tensorworks_website_address`.
- **Team:** `tensorworks_role`, `tensorworks_agent` and `tensorworks_member` (access for people already on the team).
- **Organization:** `tensorworks_organization` and `tensorworks_org_domain`.

Data sources: `tensorworks_whoami`, `tensorworks_project`, `tensorworks_space`, `tensorworks_people`, `tensorworks_team` and `tensorworks_sign_in`.

The provider never does anything that is charged. It doesn't register, renew or transfer domains, buy certificates, turn auto-renew on, or invite people.
