data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_environments" "all" {
  project_id = data.betterado_project.example.id
}

output "environment_names" {
  value = [for environment in data.betterado_environments.all.environments : environment.name]
}
