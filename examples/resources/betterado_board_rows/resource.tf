data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

# The swimlanes of the team's Epics board. The set is replaced as a whole on
# every apply. The row without a name is the board's default lane: it always
# exists, and can be moved among the others.
resource "betterado_board_rows" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Epics"

  rows = [
    {
      name  = "Expedite"
      color = "#ff0000"
    },
    {},
    {
      name = "Waiting"
    },
  ]
}
