data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_tags" "example" {
  project_id = data.betterado_project.example.id
  release_id = 42
}

output "release_tags" {
  value = data.betterado_release_tags.example.tags
}
