data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_history" "example" {
  project_id = data.betterado_project.example.id
  release_id = 42
}

output "release_change_types" {
  value = [for revision in data.betterado_release_history.example.revisions : revision.change_type]
}
