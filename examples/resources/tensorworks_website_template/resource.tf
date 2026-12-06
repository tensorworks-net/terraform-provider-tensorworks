# takes over the / page every new website starts with
resource "tensorworks_website_template" "example" {
  project_id = tensorworks_project.example.id
  website_id = tensorworks_website.example.id
  kind       = "page"
  name       = "/"
  body       = "{% layout 'default', title: 'Home' %}{% block content %}<h1>{{ site.name }}</h1>{% endblock %}"
}
