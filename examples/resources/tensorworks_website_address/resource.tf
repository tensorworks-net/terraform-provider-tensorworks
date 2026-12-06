resource "tensorworks_website_address" "example" {
  project_id = tensorworks_project.example.id
  domains_id = tensorworks_domains.example.id
  host       = "www.${tensorworks_hosted_domain.example.domain}"
  website_id = tensorworks_website.example.id
}
