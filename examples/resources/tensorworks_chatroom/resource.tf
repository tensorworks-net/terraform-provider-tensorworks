resource "tensorworks_chatroom" "example" {
  project_id = tensorworks_project.example.id
  name       = "General"
}
