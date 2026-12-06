# Fastmail's MX, SPF and DKIM records, kept by the app
resource "tensorworks_domain_mail" "example" {
  project_id  = tensorworks_project.example.id
  domains_id  = tensorworks_domains.example.id
  domain      = tensorworks_hosted_domain.example.domain
  provider_id = "fastmail"
}
