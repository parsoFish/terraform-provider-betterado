data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

data "betterado_iteration" "sprint" {
  project_id     = data.betterado_project.example.id
  path           = "Sprint 1"
  fetch_children = false
}

data "betterado_team_members" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

data "betterado_team_member_capacity" "example" {
  project_id     = data.betterado_project.example.id
  team_id        = data.betterado_team.example.id
  iteration_id   = data.betterado_iteration.sprint.id
  team_member_id = data.betterado_team_members.example.members[0].id
}

output "member_activities" {
  value = data.betterado_team_member_capacity.example.activities
}
