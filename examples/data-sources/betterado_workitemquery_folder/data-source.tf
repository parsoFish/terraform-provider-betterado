data "betterado_project" "example" {
  name = "my-project"
}

# By path.
data "betterado_workitemquery_folder" "shared" {
  project_id = data.betterado_project.example.id
  path       = "Shared Queries"
}

# By id.
data "betterado_workitemquery_folder" "by_id" {
  project_id = data.betterado_project.example.id
  id         = data.betterado_workitemquery_folder.shared.id
}

output "shared_children" {
  value = data.betterado_workitemquery_folder.shared.children[*].name
}
