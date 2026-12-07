data "betterado_project" "example" {
  name = "MyProject"
}

# The team needs a backlog iteration before it can take iterations; the project's default
# team has one. A team created with betterado_team has none until betterado_team_settings
# sets backlog_iteration_id.
data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyProject Team"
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
  team_id      = data.betterado_team.example.id
  iteration_id = betterado_iteration.example.id
}
