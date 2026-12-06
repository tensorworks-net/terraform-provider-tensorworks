# DNS hosting for a domain registered elsewhere. Add the TXT record verification_name = verification_value
# at its current DNS host; with verify = true, apply waits until it answers.
resource "tensorworks_hosted_domain" "example" {
  project_id   = tensorworks_project.example.id
  domains_id   = tensorworks_domains.example.id
  domain       = "example.net"
  folder_id    = tensorworks_domain_folder.example.id
  verify       = true
  copy_records = false # its records are all tensorworks_dns_record resources
}

output "nameservers" {
  value = tensorworks_hosted_domain.example.nameservers
}
