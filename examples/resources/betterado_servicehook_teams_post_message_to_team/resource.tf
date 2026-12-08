data "betterado_project" "example" {
  name = "ExampleProject"
}

# Post a message to a Microsoft Teams channel through its connector when a push reaches the project.
resource "betterado_servicehook_teams_post_message_to_team" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  teams_url = var.teams_connector_url
}

variable "teams_connector_url" {
  type        = string
  description = "Webhook URL of the Microsoft Teams connector."
  sensitive   = true
}
