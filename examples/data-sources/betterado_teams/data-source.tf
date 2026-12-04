data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_teams" "example" {
  project_id = data.betterado_project.example.id
}

output "team_names" {
  value = [for t in data.betterado_teams.example.teams : t.name]
}
