data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleProject Team"
}

# One Kanban board of the team, by the name of its backlog level.
# Set `id` instead of `name` to look a board up by its GUID.
data "betterado_board" "stories" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  name       = "Stories"
}

output "stories_board_column_ids" {
  value = [for c in data.betterado_board.stories.columns : c.id]
}
