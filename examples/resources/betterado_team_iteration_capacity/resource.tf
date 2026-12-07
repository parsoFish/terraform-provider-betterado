data "betterado_project" "example" {
  name = "Contoso Web"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Contoso Web Team"
}

data "betterado_team_members" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

data "betterado_iteration" "sprint" {
  project_id     = data.betterado_project.example.id
  path           = "Sprint 1"
  fetch_children = false
}

# Writes the whole capacity of the iteration in one replace. Members of the team
# that are not listed are reset to no capacity. Do not manage the same iteration
# with betterado_team_member_capacity as well.
resource "betterado_team_iteration_capacity" "example" {
  project_id   = data.betterado_project.example.id
  team_id      = data.betterado_team.example.id
  iteration_id = data.betterado_iteration.sprint.id

  team_members = [
    {
      team_member_id = data.betterado_team_members.example.members[0].id
      activities = [
        { name = "Development", capacity_per_day = 6.5 },
        { name = "Testing", capacity_per_day = 2 },
      ]
      days_off = [
        { start = "2026-12-14T00:00:00Z", end = "2026-12-15T00:00:00Z" },
      ]
    },
  ]
}

output "total_capacity_per_day" {
  value = betterado_team_iteration_capacity.example.total_capacity_per_day
}
