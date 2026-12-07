data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

data "betterado_board_rows" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Epics"
}

output "swimlane_names" {
  value = [for r in data.betterado_board_rows.example.rows : r.name if r.name != null]
}
