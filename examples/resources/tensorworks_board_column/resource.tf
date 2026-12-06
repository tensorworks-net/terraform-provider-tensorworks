# a new column, kept just before Done even if someone moves it in the app
resource "tensorworks_board_column" "example" {
  project_id       = tensorworks_project.example.id
  board_id         = tensorworks_board.example.id
  name             = "Blocked"
  wip_limit        = 3
  before_column_id = tensorworks_board.example.default_column_ids["Done"]
}

# the Done column the board started with, adopted and renamed
resource "tensorworks_board_column" "shipped" {
  project_id      = tensorworks_project.example.id
  board_id        = tensorworks_board.example.id
  adopt_column_id = tensorworks_board.example.default_column_ids["Done"]
  name            = "Shipped"
  hide_after_days = 14
}
