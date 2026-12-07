data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyProject Team"
}

data "betterado_team_settings" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "bugs_behavior" {
  value = data.betterado_team_settings.example.bugs_behavior
}

output "default_iteration" {
  value = data.betterado_team_settings.example.default_iteration_path
}
