# a small file (up to 2 MiB); changing its content uploads a new version
resource "tensorworks_file" "example" {
  project_id = tensorworks_project.example.id
  space_id   = tensorworks_files.example.id
  folder_id  = tensorworks_file_folder.example.id
  name       = "brief.md"
  content    = "# Launch brief\n\nOne page, plain language.\n"
}
