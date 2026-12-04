data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# Found by repository and pull request ID; leave repository_id out to find it by ID alone.
data "betterado_git_pull_request" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  pull_request_id = 42
}

output "pull_request_merge_status" {
  value = data.betterado_git_pull_request.example.merge_status
}
