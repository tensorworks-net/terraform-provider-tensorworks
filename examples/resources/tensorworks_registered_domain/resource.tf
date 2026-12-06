# a domain registered in the app, managed here; Terraform never registers or renews one
resource "tensorworks_registered_domain" "example" {
  project_id = tensorworks_project.example.id
  domains_id = tensorworks_domains.example.id
  domain     = "example.com"
  locked     = true
  privacy    = true
  auto_renew = false
}
