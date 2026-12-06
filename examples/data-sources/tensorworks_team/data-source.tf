data "tensorworks_team" "example" {}

output "agents" {
  value = data.tensorworks_team.example.agents_by_name
}
