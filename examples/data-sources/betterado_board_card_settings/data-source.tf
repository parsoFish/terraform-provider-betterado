data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

data "betterado_board_card_settings" "stories" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"
}

output "story_card_fields" {
  value = data.betterado_board_card_settings.stories.cards
}
