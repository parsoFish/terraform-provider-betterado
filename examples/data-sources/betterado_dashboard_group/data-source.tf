data "betterado_project" "example" {
  name = "example-project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-team"
}

data "betterado_dashboard_group" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "dashboard_names" {
  value = [for entry in data.betterado_dashboard_group.example.dashboard_entries : entry.name]
}
