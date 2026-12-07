data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# The open pull requests into main.
data "betterado_git_pull_requests" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  status        = "active"
  target_branch = "refs/heads/main"
}

output "open_pull_request_titles" {
  value = [for pr in data.betterado_git_pull_requests.example.pull_requests : pr.title]
}
