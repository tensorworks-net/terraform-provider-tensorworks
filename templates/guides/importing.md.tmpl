---
page_title: "Importing what you already have"
subcategory: ""
description: |-
  Bring an existing Tensorworks project and its resources under Terraform, and confirm with a plan that nothing will be updated or replaced.
---

# Importing what you already have

This guide brings a project and a board that already exist in Tensorworks under Terraform, and ends with a plan that proves nothing will change. The same steps work for every resource but [`tensorworks_website_release`](../resources/website_release), which cannot be imported.

It needs provider 0.1.2 or later, and Terraform 1.6 or later or OpenTofu 1.7 or later. Set `TENSORWORKS_AGENT_TOKEN` as in [Getting started](getting-started).

## 1. Pin the provider

Create `main.tf`:

```terraform
terraform {
  required_providers {
    tensorworks = {
      source  = "tensorworks-net/tensorworks"
      version = "~> 0.1.2"
    }
  }
}

# reads TENSORWORKS_AGENT_TOKEN
provider "tensorworks" {}
```

Run `terraform init` and commit `.terraform.lock.hcl` with your configuration. The constraint keeps you on 0.1 patch releases, and the lock file keeps everyone, CI included, on the exact version you tested until you run `terraform init -upgrade`. A plan that was empty then stays empty until you choose to upgrade.

## 2. Say what to import

Create `imports.tf`. The data sources look the project and the board up by name, so you don't have to find their ids:

```terraform
data "tensorworks_project" "launch" {
  name = "Launch"
}

data "tensorworks_space" "plan" {
  project_id = data.tensorworks_project.launch.id
  kind       = "board"
  name       = "Plan"
}

import {
  to = tensorworks_project.launch
  id = data.tensorworks_project.launch.id
}

import {
  to = tensorworks_board.plan
  id = "${data.tensorworks_project.launch.id}/${data.tensorworks_space.plan.id}"
}
```

An import id is the path to the thing, joined by `/`. Each resource's page gives its form under **Import**. `terraform import <address> <id>` takes the same ids, if you'd rather import from the command line.

## 3. Write the matching configuration

Let Terraform write it from what the import reads:

```shell
terraform plan -generate-config-out=generated.tf
```

`generated.tf` now holds a `tensorworks_project` and a `tensorworks_board` with the settings they have today. Read it, delete the lines that say `= null`, and replace the ids with references where you like (`project_id = tensorworks_project.launch.id`). You can write the configuration by hand instead. Either way, the plan in the next step tells you whether it matches.

A [`tensorworks_file`](../resources/file) is the one resource Terraform cannot generate, because no read answers a file's content. Write it by hand with the content the file has now.

## 4. Check the plan before importing

```shell
terraform plan
```

The last line should read:

```
Plan: 2 to import, 0 to add, 0 to change, 0 to destroy.
```

Anything other than zero to add, change and destroy is a difference between your configuration and what exists. Nothing has been imported or changed yet, so fix the configuration and plan again:

- **An update in place** names the attributes that differ. Change the configuration to the value on the left of the arrow to keep what exists, or leave it to have Terraform change it.
- **A replacement** destroys the thing and makes a new one. The plan marks the attribute that causes it with `# forces replacement`. Set that attribute to what the thing has now.
- **Something to add** is a resource block with no matching `import` block.

## 5. Import, then confirm

```shell
terraform apply
terraform plan -detailed-exitcode
echo $?
```

The apply records the two imports in the state and changes nothing in Tensorworks. The plan after it should report no changes and exit with `0`:

| Exit code | Meaning |
|---|---|
| `0` | No changes. The configuration matches what exists. |
| `1` | The plan failed. |
| `2` | The plan has changes. Read it before you apply. |

Run the same command in CI to catch drift: it exits `2` when someone changes in the app what Terraform manages. It also exits `2` before the apply in this step, because an import that hasn't been applied counts as a change. That is why step 4 reads the plan's last line instead.

Delete `imports.tf` once the imports are applied, or keep it as a record. Applied `import` blocks do nothing.

## Settings no read answers

A few settings say how Terraform should act, or hold something the API never gives back. An import leaves them empty, so setting them shows as an update in place on the first plan after the import. Applying it records them in the state and changes nothing in Tensorworks, except where the table says so.

| Setting | On | After an import |
|---|---|---|
| `on_destroy` | projects, boards, chatrooms, files, calendars, websites, domains | Imported as `archive`, the default. `on_destroy = "delete"` shows as an update. |
| `columns` | `tensorworks_board` | Used only when a board is created. Leave it out. |
| `adopt_column_id` | `tensorworks_board_column` | Leave it out, or set it to the column's own id. |
| `before_column_id`, `before_key` | `tensorworks_board_column`, `tensorworks_board_field` | Unset leaves the order alone. Set, the column or field is moved there if it isn't there already. |
| `content`, `content_base64` | `tensorworks_file` | Required. Give the content the file has: its id is the SHA-256 of its content, so matching content uploads nothing. |
| `verify`, `verify_timeout_minutes`, `copy_records` | `tensorworks_hosted_domain` | Used only when the domain is added. Leave them out for a domain already verified. |
| `auto_renew`, `nameservers` | `tensorworks_registered_domain` | Unset leaves them as they are. Set, they are applied. |
| `certificate_pem`, `private_key_pem` | `tensorworks_certificate` (uploaded) | Required. Give the certificate and key already uploaded: they are recorded, not uploaded again. |
| `token` | `tensorworks_agent` | Empty. A token is answered only when the agent is made. |

A website imports without its release. Add a [`tensorworks_website_release`](../resources/website_release) afterwards: creating it publishes the website as it is.
