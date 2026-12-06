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
