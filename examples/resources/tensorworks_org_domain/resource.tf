# lets people at acme.example join on their own (Enterprise), once the TXT record is answered
resource "tensorworks_org_domain" "example" {
  domain = "acme.example"
}

output "org_domain_txt" {
  value = "${tensorworks_org_domain.example.verification_name} = ${tensorworks_org_domain.example.verification_value}"
}
