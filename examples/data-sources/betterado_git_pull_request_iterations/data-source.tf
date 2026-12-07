data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_pull_request_iterations" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  pull_request_id = 42
  include_commits = true
  include_changes = true
}

output "latest_iteration_source_commit" {
  value = data.betterado_git_pull_request_iterations.example.iterations[length(data.betterado_git_pull_request_iterations.example.iterations) - 1].source_commit_id
}
