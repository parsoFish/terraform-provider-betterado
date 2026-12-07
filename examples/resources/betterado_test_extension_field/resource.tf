data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_test_extension_field" "region" {
  project_id = data.betterado_project.example.id
  name       = "Region"
  type       = "string"
  scope      = "testResult"
}
