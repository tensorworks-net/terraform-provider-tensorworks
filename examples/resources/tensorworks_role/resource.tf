# reads the roadmap board and nothing else
resource "tensorworks_role" "example" {
  name   = "Roadmap readers"
  grants = ["${tensorworks_project.example.id}/${tensorworks_board.example.id}"]
  limits = { "${tensorworks_project.example.id}/${tensorworks_board.example.id}" = [] } # read only
}
