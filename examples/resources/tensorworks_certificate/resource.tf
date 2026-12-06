# a free Let's Encrypt certificate for another name (the domain and its www get one by themselves)
resource "tensorworks_certificate" "example" {
  project_id = tensorworks_project.example.id
  domains_id = tensorworks_domains.example.id
  host       = "app.${tensorworks_hosted_domain.example.domain}"
  depends_on = [tensorworks_dns_record.example]
}

# a certificate of your own
resource "tensorworks_certificate" "uploaded" {
  project_id      = tensorworks_project.example.id
  domains_id      = tensorworks_domains.example.id
  domain          = tensorworks_hosted_domain.example.domain
  certificate_pem = file("certs/example.net.pem")
  private_key_pem = file("certs/example.net.key")
}
