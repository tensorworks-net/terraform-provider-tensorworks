resource "tensorworks_board_field" "example" {
  project_id = tensorworks_project.example.id
  board_id   = tensorworks_board.example.id
  kind       = "select"
  name       = "Platform"
  options    = ["iOS", "Android", "Web"]
  on_card    = true
}

resource "tensorworks_board_field" "points" {
  project_id = tensorworks_project.example.id
  board_id   = tensorworks_board.example.id
  kind       = "points"
  name       = "Points"
  before_key = tensorworks_board_field.example.key
}
