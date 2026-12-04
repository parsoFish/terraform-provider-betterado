data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_project_tags" "example" {
  project_id = data.betterado_project.example.id
}

output "project_tags" {
  value = data.betterado_project_tags.example.tags
}
