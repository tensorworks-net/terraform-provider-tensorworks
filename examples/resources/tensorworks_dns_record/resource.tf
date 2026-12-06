resource "tensorworks_dns_record" "example" {
  project_id = tensorworks_project.example.id
  domains_id = tensorworks_domains.example.id
  domain     = tensorworks_hosted_domain.example.domain
  type       = "A"
  name       = "app"
  value      = "203.0.113.10"
}
