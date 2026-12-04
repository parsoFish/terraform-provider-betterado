data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_project_tags" "example" {
  project_id = data.betterado_project.example.id
  tags       = ["platform", "internal"]
}
