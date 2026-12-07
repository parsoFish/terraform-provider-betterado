data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# The effective backlog configuration of the team, derived from its process.
data "betterado_team_backlog_configuration" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "requirement_backlog_name" {
  value = data.betterado_team_backlog_configuration.example.requirement_backlog.name
}

output "bugs_behavior" {
  value = data.betterado_team_backlog_configuration.example.bugs_behavior
}
