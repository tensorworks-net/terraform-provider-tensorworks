---
page_title: "Getting started"
subcategory: ""
description: |-
  From an empty Tensorworks organization to a project with a board, a chatroom and a calendar, managed by Terraform.
---

# Getting started

This guide sets up the provider and uses it to create a project with a board, a chatroom and a calendar. It takes about ten minutes.

## 1. Make an organization

[Sign up for Tensorworks](https://tensorworks.net/register) if you haven't. You land in an organization of your own, as its owner, on the Free plan. No card is needed. The Free plan allows five resources (boards, chatrooms, calendars and so on), which is enough for this guide. [Pricing](https://tensorworks.net/pricing) lists what each plan allows.

## 2. Connect an agent for Terraform

Terraform works as an agent of yours. It acts on your behalf in one organization, and what it does carries your name with the agent tagged as co-author. Agents are free and never count as people on your plan.

1. Open **Account › Connected agents** and choose **Connect with a private MCP link**.
2. Name it `Terraform` and choose your organization. You own it, so the agent has full access, which is what lets it create projects and resources.
3. Choose **Create link** and copy the link. It is shown once.

The link ends in a long secret. Your token is that secret with `twa_` in front:

```shell
export TENSORWORKS_AGENT_TOKEN="twa_<the secret from the end of the link>"
```

Anyone with the token acts on your behalf, so keep it in a secret store or a CI variable, not in your configuration. The [agents guide](https://tensorworks.net/docs/guides/agents#link) has more on agents, and disconnecting an agent revokes its token.

## 3. Write a configuration

Create `main.tf`:

```terraform
terraform {
  required_providers {
    tensorworks = {
      source  = "tensorworks-net/tensorworks"
      version = "~> 0.1"
    }
  }
}

# reads TENSORWORKS_AGENT_TOKEN
provider "tensorworks" {}

resource "tensorworks_project" "launch" {
  name = "Launch"
}

resource "tensorworks_board" "plan" {
  project_id = tensorworks_project.launch.id
  name       = "Plan"
  columns    = [{ name = "Ideas" }, { name = "Doing" }, { name = "Shipped", done = true }]
}

resource "tensorworks_chatroom" "team" {
  project_id = tensorworks_project.launch.id
  name       = "Team"
}

resource "tensorworks_calendar" "dates" {
  project_id = tensorworks_project.launch.id
  name       = "Key dates"
  timezone   = "America/New_York"
}

resource "tensorworks_calendar_event" "kickoff" {
  project_id  = tensorworks_project.launch.id
  calendar_id = tensorworks_calendar.dates.id
  title       = "Kickoff"
  start       = "2027-01-11T10:00"
  end         = "2027-01-11T11:00"
}
```

## 4. Apply it

```shell
terraform init
terraform apply
```

Open Tensorworks and the Launch project is there, with its board, chatroom and calendar. Run `terraform plan` again and it reports no changes.

If someone renames the board or a column in the app, the next plan shows the change and `apply` puts it back. When someone changes a thing between your plan and your apply, the apply stops with a conflict instead of overwriting their change.

## 5. Clean up

```shell
terraform destroy
```

Destroying a project or resource archives it, so it can be restored in the app. Set `on_destroy = "delete"` on a resource to delete it for good instead.

## Next steps

- Bring in what you already have: [Importing what you already have](importing) goes from an existing project to a plan with no changes.
- Manage the team with [`tensorworks_role`](../resources/role) and [`tensorworks_member`](../resources/member).
- Host a domain's DNS with [`tensorworks_hosted_domain`](../resources/hosted_domain) and [`tensorworks_dns_record`](../resources/dns_record), and serve a website on it with [`tensorworks_website_address`](../resources/website_address).
- Read the [Tensorworks guides](https://tensorworks.net/docs/guides) for how boards, chat, files, calendars and websites work in the app.
