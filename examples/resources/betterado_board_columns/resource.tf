data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Team"
}

# The columns of the team's Stories board. The set is replaced as a whole on
# every apply: the first column is incoming, the last outgoing.
resource "betterado_board_columns" "example" {
  project_id = data.betterado_project.example.id
  team_id    = betterado_team.example.id
  board      = "Stories"

  columns = [
    {
      name           = "New"
      column_type    = "incoming"
      state_mappings = { "User Story" = "New" }
    },
    {
      name           = "Doing"
      column_type    = "inProgress"
      item_limit     = 3
      is_split       = true
      description    = "Done means reviewed"
      state_mappings = { "User Story" = "Active" }
    },
    {
      name           = "Resolved"
      column_type    = "inProgress"
      item_limit     = 5
      state_mappings = { "User Story" = "Resolved" }
    },
    {
      name           = "Closed"
      column_type    = "outgoing"
      state_mappings = { "User Story" = "Closed" }
    },
  ]
}
