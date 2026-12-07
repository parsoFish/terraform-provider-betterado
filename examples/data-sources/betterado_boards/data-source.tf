data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# The boards of the team, one per backlog level.
data "betterado_boards" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
}

output "board_names" {
  value = [for b in data.betterado_boards.example.boards : b.name]
}
