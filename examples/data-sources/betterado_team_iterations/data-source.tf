data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# Every iteration the team has subscribed to.
data "betterado_team_iterations" "all" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

# Only the current one. `current` is the one time frame the service accepts as a filter.
data "betterado_team_iterations" "current" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  timeframe  = "current"
}

output "current_iteration_path" {
  value = one(data.betterado_team_iterations.current.iterations[*].path)
}
