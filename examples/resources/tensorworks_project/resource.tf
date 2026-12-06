resource "tensorworks_project" "example" {
  name = "Acme"
}

# a subproject, deleted for good on destroy instead of archived
resource "tensorworks_project" "website" {
  name       = "Website"
  parent_id  = tensorworks_project.example.id
  on_destroy = "delete"
}
