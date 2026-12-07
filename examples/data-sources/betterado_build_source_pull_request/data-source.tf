data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_source_pull_request" "example" {
  project_id      = data.betterado_project.example.id
  provider_name   = "TfsGit"
  repository_id   = "11111111-1111-1111-1111-111111111111"
  pull_request_id = "14"
}

output "pull_request_state" {
  value = data.betterado_build_source_pull_request.example.current_state
}
