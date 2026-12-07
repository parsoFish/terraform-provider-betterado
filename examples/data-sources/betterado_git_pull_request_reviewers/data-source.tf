data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_pull_request_reviewers" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  pull_request_id = 42
}

output "approvals" {
  value = [for r in data.betterado_git_pull_request_reviewers.example.reviewers : r.display_name if r.vote >= 5]
}
