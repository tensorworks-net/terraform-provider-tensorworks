data "tensorworks_whoami" "example" {}

output "organization_id" {
  value = data.tensorworks_whoami.example.organization_id
}
