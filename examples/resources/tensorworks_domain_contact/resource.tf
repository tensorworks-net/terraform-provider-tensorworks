# the registrant for the domains resource's domains
resource "tensorworks_domain_contact" "example" {
  project_id  = tensorworks_project.example.id
  domains_id  = tensorworks_domains.example.id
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
