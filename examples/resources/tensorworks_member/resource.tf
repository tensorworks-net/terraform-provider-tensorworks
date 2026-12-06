variable "person_email" {
  type = string
}

# access for someone already on the team (Terraform never invites anyone)
resource "tensorworks_member" "example" {
  collaborator_id = data.tensorworks_team.example.by_email[lower(var.person_email)]
  role_ids        = [tensorworks_role.example.id]
}
