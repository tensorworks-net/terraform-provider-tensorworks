resource "tensorworks_board" "example" {
  project_id  = tensorworks_project.example.id
  name        = "Roadmap"
  mode        = "sprints"
  sprint_days = 14
  card_prefix = "R"
}

# a board made with columns of its own instead of To do, In progress and Done
resource "tensorworks_board" "intake" {
  project_id = tensorworks_project.example.id
  name       = "Intake"
  columns    = [{ name = "New" }, { name = "Triaged" }, { name = "Closed", done = true }]
}
