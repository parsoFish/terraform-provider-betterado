data "betterado_project" "example" {
  name = "MyProject"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Platform"
}

resource "betterado_iteration" "example" {
  project_id  = data.betterado_project.example.id
  name        = "Sprint 1"
  start_date  = "2031-03-03T00:00:00Z"
  finish_date = "2031-03-14T00:00:00Z"
}

# The team plans in this iteration. The dates and the time frame come from the
# iteration node; removing this resource takes the iteration off the team and keeps the node.
resource "betterado_team_iteration" "example" {
  project_id   = data.betterado_project.example.id
  team_id      = betterado_team.example.id
  iteration_id = betterado_iteration.example.id
}
