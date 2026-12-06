resource "tensorworks_files" "example" {
  project_id = tensorworks_project.example.id
  name       = "Specs"
}
