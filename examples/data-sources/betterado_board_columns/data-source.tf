data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

data "betterado_board_columns" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"
}

output "board_column_names" {
  value = [for c in data.betterado_board_columns.example.columns : c.name]
}
