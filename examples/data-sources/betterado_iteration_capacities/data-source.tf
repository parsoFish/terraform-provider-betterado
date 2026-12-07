data "betterado_iteration" "sprint1" {
  project_id = "00000000-0000-0000-0000-000000000000"
  path       = "Sprint 1"
}

# The capacity of the iteration, rolled up over every team that uses it.
data "betterado_iteration_capacities" "sprint1" {
  project_id   = "00000000-0000-0000-0000-000000000000"
  iteration_id = data.betterado_iteration.sprint1.id
}

output "sprint1_capacity_per_day" {
  value = data.betterado_iteration_capacities.sprint1.total_iteration_capacity_per_day
}

output "sprint1_team_ids" {
  value = [for team in data.betterado_iteration_capacities.sprint1.teams : team.team_id]
}
