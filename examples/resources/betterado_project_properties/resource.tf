data "betterado_project" "example" {
  name = "ExampleProject"
}

# Custom key/value properties of a project. The service's System.* properties
# and the project tags (betterado_project_tags) are not managed here.
resource "betterado_project_properties" "example" {
  project_id = data.betterado_project.example.id
  properties = {
    "contoso.owner"       = "platform-team"
    "contoso.cost-center" = "cc-1234"
  }
}
