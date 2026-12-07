data "betterado_project" "example" {
  name = "MyProject"
}

# Stage 30 of release 4.
data "betterado_release_environment" "example" {
  project_id     = data.betterado_project.example.id
  release_id     = 4
  environment_id = 30
}

output "stage_status" {
  value = data.betterado_release_environment.example.status
}

output "attempts" {
  value = length(data.betterado_release_environment.example.deploy_steps)
}
