# One of everything the provider manages. Nothing in it is charged for.

terraform {
  required_providers {
    tensorworks = {
      source  = "tensorworks-net/tensorworks"
      version = "~> 0.1"
    }
  }
}

# reads TENSORWORKS_AGENT_TOKEN (twa_…)
provider "tensorworks" {}

variable "person_email" {
  description = "The email of someone already on the team, to give access to. Empty to skip."
  type        = string
  default     = ""
}

data "tensorworks_whoami" "me" {}

resource "tensorworks_project" "acme" { name = "Acme" }

resource "tensorworks_project" "web" {
  name       = "Website"
  parent_id  = tensorworks_project.acme.id
  on_destroy = "delete" # gone for good on destroy, not archived
}

# ---------------------------------------------------------------- a board

resource "tensorworks_board" "roadmap" {
  project_id  = tensorworks_project.acme.id
  name        = "Roadmap"
  mode        = "sprints"
  sprint_days = 14
  sprint_noun = "Cycle"
  card_prefix = "R"
}

# the Done column every board starts with, renamed and set up
resource "tensorworks_board_column" "shipped" {
  project_id      = tensorworks_project.acme.id
  board_id        = tensorworks_board.roadmap.id
  adopt_column_id = tensorworks_board.roadmap.default_column_ids["Done"]
  name            = "Shipped"
  hide_after_days = 14
}

# kept just before Shipped, even if someone moves it in the app
resource "tensorworks_board_column" "blocked" {
  project_id       = tensorworks_project.acme.id
  board_id         = tensorworks_board.roadmap.id
  name             = "Blocked"
  wip_limit        = 3
  before_column_id = tensorworks_board_column.shipped.id
}

resource "tensorworks_board_field" "points" {
  project_id = tensorworks_project.acme.id
  board_id   = tensorworks_board.roadmap.id
  kind       = "points"
  name       = "Points"
  on_card    = true
  before_key = tensorworks_board_field.platform.key
}

resource "tensorworks_board_field" "platform" {
  project_id = tensorworks_project.acme.id
  board_id   = tensorworks_board.roadmap.id
  kind       = "select"
  name       = "Platform"
  options    = ["iOS", "Android", "Web"]
  on_card    = true
}

# a board made with columns of its own instead of To do, In progress and Done
resource "tensorworks_board" "intake" {
  project_id = tensorworks_project.acme.id
  name       = "Intake"
  on_destroy = "delete"
  columns    = [{ name = "New" }, { name = "Triaged" }, { name = "Closed", done = true }]
}

# ---------------------------------------------------------------- chat, files, calendar

resource "tensorworks_chatroom" "general" {
  project_id = tensorworks_project.acme.id
  name       = "General"
}

resource "tensorworks_files" "specs" {
  project_id = tensorworks_project.acme.id
  name       = "Specs"
}

resource "tensorworks_file_folder" "drafts" {
  project_id = tensorworks_project.acme.id
  space_id   = tensorworks_files.specs.id
  name       = "Drafts"
}

# a small file (up to 2 MiB); changing its content uploads a new version
resource "tensorworks_file" "brief" {
  project_id = tensorworks_project.acme.id
  space_id   = tensorworks_files.specs.id
  folder_id  = tensorworks_file_folder.drafts.id
  name       = "brief.md"
  content    = "# Launch brief\n\nOne page, plain language.\n"
}

resource "tensorworks_calendar" "team" {
  project_id = tensorworks_project.acme.id
  name       = "Team"
  color      = "peacock"
  timezone   = "America/New_York"
  week_start = 1
}

# a standup every weekday at 9:30 New York time
resource "tensorworks_calendar_event" "standup" {
  project_id  = tensorworks_project.acme.id
  calendar_id = tensorworks_calendar.team.id
  title       = "Standup"
  start       = "2027-01-04T09:30"
  end         = "2027-01-04T09:45"
  recurrence  = "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"
  reminders   = [5]
  link        = "https://meet.example.com/standup"
}

# ---------------------------------------------------------------- a website, published on every change

resource "tensorworks_website" "site" {
  project_id = tensorworks_project.web.id
  name       = "Launch site"
}

# takes over the / page every new website starts with
resource "tensorworks_website_template" "home" {
  project_id = tensorworks_project.web.id
  website_id = tensorworks_website.site.id
  kind       = "page"
  name       = "/"
  body       = "{% layout 'default', title: 'Home' %}{% block content %}<h1>{{ site.name }}</h1>{% endblock %}"
}

resource "tensorworks_website_template" "about" {
  project_id = tensorworks_project.web.id
  website_id = tensorworks_website.site.id
  kind       = "page"
  name       = "/about"
  body       = "{% layout 'default', title: 'About' %}{% block content %}<p>About us</p>{% endblock %}"
}

resource "tensorworks_website_release" "live" {
  project_id = tensorworks_project.web.id
  website_id = tensorworks_website.site.id
  triggers = {
    home  = tensorworks_website_template.home.body
    about = tensorworks_website_template.about.body
  }
}

# ---------------------------------------------------------------- a domain, its DNS, and the website on it

resource "tensorworks_domains" "dns" {
  project_id = tensorworks_project.acme.id
  name       = "Domains"
}

resource "tensorworks_domain_contact" "registrant" {
  project_id  = tensorworks_project.acme.id
  domains_id  = tensorworks_domains.dns.id
  role        = "owner"
  first_name  = "Alex"
  last_name   = "Rivera"
  email       = "alex@example.com"
  phone       = "+1.9195550123"
  address1    = "1 Main St"
  city        = "Raleigh"
  state       = "NC"
  postal_code = "27601"
  country     = "US"
}

# DNS hosting for a domain registered elsewhere. Add the TXT record verification_name = verification_value at its
# current DNS host (with that host's provider, say, and make this depend on it); apply waits until it answers.
resource "tensorworks_hosted_domain" "main" {
  project_id   = tensorworks_project.acme.id
  domains_id   = tensorworks_domains.dns.id
  domain       = "acme-example-launch.com"
  verify       = true
  copy_records = false # its records are all below, so none are copied from its old DNS
}

resource "tensorworks_dns_record" "app" {
  project_id = tensorworks_project.acme.id
  domains_id = tensorworks_domains.dns.id
  domain     = tensorworks_hosted_domain.main.domain
  type       = "A"
  name       = "app"
  value      = "203.0.113.10"
}

# Fastmail's MX, SPF and DKIM records, kept by the app
resource "tensorworks_domain_mail" "mail" {
  project_id  = tensorworks_project.acme.id
  domains_id  = tensorworks_domains.dns.id
  domain      = tensorworks_hosted_domain.main.domain
  provider_id = "fastmail"
}

# a free Let's Encrypt certificate for another name (the domain and its www get one by themselves)
resource "tensorworks_certificate" "app" {
  project_id = tensorworks_project.acme.id
  domains_id = tensorworks_domains.dns.id
  host       = "app.${tensorworks_hosted_domain.main.domain}"
  depends_on = [tensorworks_dns_record.app]
}

resource "tensorworks_website_address" "www" {
  project_id = tensorworks_project.acme.id
  domains_id = tensorworks_domains.dns.id
  host       = "www.${tensorworks_hosted_domain.main.domain}"
  website_id = tensorworks_website.site.id
}

# ---------------------------------------------------------------- the team and the organization

resource "tensorworks_role" "roadmap_readers" {
  name   = "Roadmap readers"
  grants = ["${tensorworks_project.acme.id}/${tensorworks_board.roadmap.id}"]
  limits = { "${tensorworks_project.acme.id}/${tensorworks_board.roadmap.id}" = [] } # read only
}

# an agent for a CI job, with its own token
resource "tensorworks_agent" "ci" {
  name   = "Deploys"
  grants = ["${tensorworks_project.web.id}/all"]
}

data "tensorworks_team" "team" {}

resource "tensorworks_member" "person" {
  count           = var.person_email == "" ? 0 : 1
  collaborator_id = data.tensorworks_team.team.by_email[lower(var.person_email)]
  role_ids        = [tensorworks_role.roadmap_readers.id]
}

resource "tensorworks_organization" "org" {
  name           = "Acme"
  max_file_bytes = 10737418240 # 10 GiB
}

output "site" { value = tensorworks_website_release.live.url }

output "ci_token" {
  value     = tensorworks_agent.ci.token
  sensitive = true
}
