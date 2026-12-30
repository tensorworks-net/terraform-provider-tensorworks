# an agent made with version 0.1, kept for its token (new ones are connected in the app)
resource "tensorworks_agent" "example" {
  name   = "Deploys"
  grants = ["${tensorworks_project.website.id}/all"]
}

output "ci_token" {
  value     = tensorworks_agent.example.token
  sensitive = true
}
