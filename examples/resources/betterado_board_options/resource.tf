data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# The API reference documents neither the keys nor a way to read the options back.
# Use the keys your own traffic capture of the board settings shows.
resource "betterado_board_options" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"

  options = {
    "example-key" = "example-value"
  }
}
