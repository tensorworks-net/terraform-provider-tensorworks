resource "tensorworks_file_folder" "example" {
  project_id = tensorworks_project.example.id
  space_id   = tensorworks_files.example.id
  name       = "Drafts"
}
