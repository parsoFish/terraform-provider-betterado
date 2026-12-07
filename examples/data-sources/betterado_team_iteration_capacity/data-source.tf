data "betterado_project" "example" {
  name = "Contoso Web"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Contoso Web Team"
}

data "betterado_iteration" "sprint" {
  project_id     = data.betterado_project.example.id
  path           = "Sprint 1"
  fetch_children = false
}

data "betterado_team_iteration_capacity" "example" {
  project_id   = data.betterado_project.example.id
  team_id      = data.betterado_team.example.id
  iteration_id = data.betterado_iteration.sprint.id
}

output "total_capacity_per_day" {
  value = data.betterado_team_iteration_capacity.example.total_capacity_per_day
}

output "total_days_off" {
  value = data.betterado_team_iteration_capacity.example.total_days_off
}
