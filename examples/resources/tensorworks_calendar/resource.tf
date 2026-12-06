resource "tensorworks_calendar" "example" {
  project_id = tensorworks_project.example.id
  name       = "Team"
  color      = "peacock"
  timezone   = "America/New_York"
  week_start = 1
}
