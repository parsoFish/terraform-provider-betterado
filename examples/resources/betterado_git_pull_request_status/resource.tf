data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# A status that an external tool reports on a pull request.
resource "betterado_git_pull_request_status" "example" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  pull_request_id = 42
  context_name    = "security-scan"
  context_genre   = "continuous-security"
  state           = "succeeded"
  description     = "No findings"
  target_url      = "https://scanner.example.com/runs/1234"
}
