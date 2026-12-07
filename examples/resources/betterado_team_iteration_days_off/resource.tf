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

# The days the whole team is off in one of its iterations. The iteration must already
# be one of the team's iterations.
resource "betterado_team_iteration_days_off" "example" {
  project_id   = data.betterado_project.example.id
  team_id      = data.betterado_team.example.id
  iteration_id = data.betterado_iteration.sprint.id

  days_off = [
    { start = "2026-12-24T00:00:00Z", end = "2026-12-26T00:00:00Z" },
    { start = "2027-01-01T00:00:00Z", end = "2027-01-01T00:00:00Z" },
  ]
}
