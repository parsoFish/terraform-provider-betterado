data "betterado_project" "example" {
  name = "ExampleProject"
}

# Post a work item event to an Azuqua FLO.
resource "betterado_servicehook_azuqua_post_event_to_flo" "example" {
  publisher_id = "tfs"
  event_type   = "workitem.created"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  webhook_id   = "example-webhook-id"
  client_token = var.azuqua_client_token # kept from this configuration; the service never returns it
}

variable "azuqua_client_token" {
  type        = string
  description = "Client token of the Azuqua FLO."
  sensitive   = true
}
