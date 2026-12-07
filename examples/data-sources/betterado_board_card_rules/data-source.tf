data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

data "betterado_board_card_rules" "stories" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"
}

output "story_card_rule_names" {
  value = [for rule in data.betterado_board_card_rules.stories.rules : rule.name]
}
