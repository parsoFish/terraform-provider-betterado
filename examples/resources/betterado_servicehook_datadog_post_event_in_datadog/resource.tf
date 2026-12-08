data "betterado_project" "example" {
  name = "ExampleProject"
}

# Post an event to Datadog when a work item is created.
resource "betterado_servicehook_datadog_post_event_in_datadog" "example" {
  publisher_id = "tfs"
  event_type   = "workitem.created"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  api_key      = var.datadog_api_key # kept from this configuration; the service never returns it
  account_type = "eu"
}

variable "datadog_api_key" {
  type        = string
  description = "Datadog API key."
  sensitive   = true
}
