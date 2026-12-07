data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

# The fields shown on the cards of the Stories board, in the order they appear.
# The fields of one work item type are listed together and include System.Title.
resource "betterado_board_card_settings" "stories" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id
  board      = "Stories"

  cards = [
    { work_item_type = "User Story", field_identifier = "System.Id" },
    { work_item_type = "User Story", field_identifier = "System.Title" },
    { work_item_type = "User Story", field_identifier = "System.AssignedTo", display_format = "AvatarAndFullName" },
    { work_item_type = "User Story", field_identifier = "System.State" },
    { work_item_type = "User Story", field_identifier = "Microsoft.VSTS.Scheduling.StoryPoints" },
  ]
}
