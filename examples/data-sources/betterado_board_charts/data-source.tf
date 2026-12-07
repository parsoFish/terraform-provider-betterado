data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# The charts of the team's Stories board. Set `board` to a board id to look the board up by its GUID.
data "betterado_board_charts" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"
}

output "chart_names" {
  value = [for c in data.betterado_board_charts.example.charts : c.name]
}
