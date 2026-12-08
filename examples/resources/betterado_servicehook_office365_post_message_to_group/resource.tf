data "betterado_project" "example" {
  name = "ExampleProject"
}

# Post a message to an Office 365 group through its connector when a push reaches the project.
resource "betterado_servicehook_office365_post_message_to_group" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  office_connector_url = var.office_connector_url
}

variable "office_connector_url" {
  type        = string
  description = "Webhook URL of the Microsoft 365 connector."
  sensitive   = true
}
