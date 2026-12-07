data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Project Team"
}

# The fields shown on the cards of the team's taskboard, in the order they appear.
# The fields of every work item type listed include System.Title.
#
# The service accepts these settings but cannot return them, so the resource is
# write-only: it does not detect changes made outside Terraform and cannot be
# imported, and destroying it leaves the settings on the service as they are.
resource "betterado_taskboard_card_settings" "example" {
  project_id = data.betterado_project.example.id
  team_id    = data.betterado_team.example.id

  cards = [
    { work_item_type = "Task", field_identifier = "System.Id" },
    { work_item_type = "Task", field_identifier = "System.Title" },
    { work_item_type = "Task", field_identifier = "System.AssignedTo", display_format = "AvatarAndFullName" },
    { work_item_type = "Bug", field_identifier = "System.Title" },
    { work_item_type = "Bug", field_identifier = "System.State" },
  ]
}
