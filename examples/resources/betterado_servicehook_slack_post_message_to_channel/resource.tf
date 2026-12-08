data "betterado_project" "example" {
  name = "ExampleProject"
}

# Post a message to a Slack channel when a push reaches the project.
resource "betterado_servicehook_slack_post_message_to_channel" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  url                    = var.slack_webhook_url
  business_justification = "Tell the channel about pushes"
}

variable "slack_webhook_url" {
  type        = string
  description = "Slack incoming webhook URL."
  sensitive   = true
}
