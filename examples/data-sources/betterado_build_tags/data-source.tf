data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_build_tags" "example" {
  project_id = data.betterado_project.example.id
}

output "build_tags" {
  value = data.betterado_build_tags.example.tags
}
