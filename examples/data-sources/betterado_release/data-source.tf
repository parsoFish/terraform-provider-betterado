data "betterado_project" "example" {
  name = "MyProject"
}

# A release is created by a person or a trigger; read it by its numeric ID.
data "betterado_release" "example" {
  project_id = data.betterado_project.example.id
  release_id = 42
}

output "release_status" {
  value = data.betterado_release.example.status
}

output "stage_statuses" {
  value = { for env in data.betterado_release.example.environments : env.name => env.status }
}
