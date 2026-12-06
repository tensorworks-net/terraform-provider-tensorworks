# who can open a resource
data "tensorworks_people" "example" {
  project_id = data.tensorworks_project.example.id
  space_id   = data.tensorworks_space.example.id
}
