data "betterado_project" "example" {
  name = "ExampleProject"
}

# Add a private comment to a Zendesk ticket when a work item is commented on.
resource "betterado_servicehook_zendesk_create_private_comment" "example" {
  publisher_id = "tfs"
  event_type   = "workitem.commented"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  account_name = "example"
  username     = "agent@example.com"
  api_token    = var.zendesk_api_token # kept from this configuration; the service never returns it
}

variable "zendesk_api_token" {
  type        = string
  description = "Zendesk API token."
  sensitive   = true
}
