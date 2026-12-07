data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# The iteration must already be one of the team's iterations.
data "betterado_iteration" "sprint" {
  project_id     = data.betterado_project.example.id
  path           = "Sprint 1"
  fetch_children = false
}

data "betterado_team_members" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

# One member's capacity in one iteration: hours per day for each activity, and
# the days the member is off. Destroying the resource resets the capacity to
# empty: the API has no delete.
resource "betterado_team_member_capacity" "example" {
  project_id     = data.betterado_project.example.id
  team_id        = data.betterado_team.example.id
  iteration_id   = data.betterado_iteration.sprint.id
  team_member_id = data.betterado_team_members.example.members[0].id

  activities = [
    { name = "Development", capacity_per_day = 6.5 },
    { name = "Testing", capacity_per_day = 2 },
  ]

  days_off = [
    { start = "2026-12-14T00:00:00Z", end = "2026-12-15T00:00:00Z" },
  ]
}
