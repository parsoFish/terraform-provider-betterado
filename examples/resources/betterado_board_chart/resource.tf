data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# Change the cumulative flow chart of the Stories board of a team: start it on a given
# day and leave the first (incoming) column out.
resource "betterado_board_chart" "example" {
  project_id           = data.betterado_project.example.id
  team_id              = data.betterado_team.example.id
  board                = "Stories"
  name                 = "cumulativeFlow"
  start_date           = "2026-02-02T00:00:00Z"
  hide_incoming_column = true
}
