data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_commit_changes" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  commit_id     = "0123456789abcdef0123456789abcdef01234567"
}

output "changed_paths" {
  value = [for change in data.betterado_git_commit_changes.example.changes : change.path]
}
