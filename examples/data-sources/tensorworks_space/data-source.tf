data "tensorworks_space" "example" {
  project_id = data.tensorworks_project.example.id
  kind       = "board"
  name       = "Campaigns"
}
