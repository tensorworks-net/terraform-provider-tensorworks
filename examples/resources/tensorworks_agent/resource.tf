# an agent for a CI job, with a token of its own
resource "tensorworks_agent" "example" {
  name   = "Deploys"
  grants = ["${tensorworks_project.website.id}/all"]
}

output "ci_token" {
  value     = tensorworks_agent.example.token
  sensitive = true
}
