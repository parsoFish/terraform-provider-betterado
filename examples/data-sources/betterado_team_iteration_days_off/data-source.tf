data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

data "betterado_iteration" "sprint" {
  project_id     = data.betterado_project.example.id
  path           = "/Sprint 1"
  fetch_children = false
}

# Read the days the whole team is off in one of its iterations.
data "betterado_team_iteration_days_off" "example" {
  project_id   = data.betterado_project.example.id
  team_id      = data.betterado_team.example.id
  iteration_id = data.betterado_iteration.sprint.id
}

output "days_off" {
  value = data.betterado_team_iteration_days_off.example.days_off
}
