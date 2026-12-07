data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# Read the settings of the cumulative flow chart of a team's Stories board.
data "betterado_board_chart" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"
  name       = "cumulativeFlow"
}

output "chart_start_date" {
  value = data.betterado_board_chart.example.start_date
}
