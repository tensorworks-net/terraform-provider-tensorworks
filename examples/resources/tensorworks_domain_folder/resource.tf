resource "tensorworks_domain_folder" "example" {
  project_id = tensorworks_project.example.id
  space_id   = tensorworks_domains.example.id
  name       = "Clients"
}
