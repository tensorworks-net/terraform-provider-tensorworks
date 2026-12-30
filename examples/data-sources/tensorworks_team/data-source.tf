data "tensorworks_team" "example" {}

output "ids_by_email" {
  value = data.tensorworks_team.example.by_email
}
