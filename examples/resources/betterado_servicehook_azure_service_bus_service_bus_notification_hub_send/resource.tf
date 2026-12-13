data "betterado_project" "example" {
  name = "ExampleProject"
}

# Send a notification to an Azure Service Bus notification hub when a build completes.
resource "betterado_servicehook_azure_service_bus_service_bus_notification_hub_send" "example" {
  publisher_id = "tfs"
  event_type   = "build.complete"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  connection_string     = var.service_bus_connection_string # kept from this configuration; the service never returns it
  notification_hub_name = "example-hub"
  tags_expression       = "(release || hotfix) && !draft"
}

variable "service_bus_connection_string" {
  type        = string
  description = "Connection string of the Service Bus namespace."
  sensitive   = true
}
