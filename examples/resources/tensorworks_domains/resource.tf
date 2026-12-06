resource "tensorworks_domains" "example" {
  project_id = tensorworks_project.example.id
  name       = "Domains"
}
