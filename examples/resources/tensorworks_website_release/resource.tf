# publishes the website again whenever a template changes
resource "tensorworks_website_release" "example" {
  project_id = tensorworks_project.example.id
  website_id = tensorworks_website.example.id
  triggers = {
    home = tensorworks_website_template.example.body
  }
}

output "site_url" {
  value = tensorworks_website_release.example.url
}
