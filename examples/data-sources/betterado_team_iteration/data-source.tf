data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyProject Team"
}

data "betterado_iteration" "example" {
  project_id = data.betterado_project.example.id
  path       = "Iteration 1"
}

data "betterado_team_iteration" "example" {
  project_id   = data.betterado_project.example.id
  team_id      = data.betterado_team.example.id
  iteration_id = data.betterado_iteration.example.id
}

output "time_frame" {
  value = data.betterado_team_iteration.example.time_frame
}
