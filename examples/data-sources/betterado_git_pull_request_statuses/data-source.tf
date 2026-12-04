data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_pull_request_statuses" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  pull_request_id = 42
}

output "failed_checks" {
  value = [for s in data.betterado_git_pull_request_statuses.example.statuses : s.context_name if s.state == "failed"]
}
