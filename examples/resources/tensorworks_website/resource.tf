resource "tensorworks_website" "example" {
  project_id = tensorworks_project.example.id
  name       = "Launch site"
}
