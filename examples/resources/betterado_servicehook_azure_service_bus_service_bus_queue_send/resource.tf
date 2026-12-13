data "betterado_project" "example" {
  name = "ExampleProject"
}

# Send a message to an Azure Service Bus queue when a build completes.
resource "betterado_servicehook_azure_service_bus_service_bus_queue_send" "example" {
  publisher_id = "tfs"
  event_type   = "build.complete"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  connection_string        = var.service_bus_connection_string # kept from this configuration; the service never returns it
  queue_name               = "example-queue"
  bypass_serializer        = true
  resource_details_to_send = "minimal"
  messages_to_send         = "text"
}

variable "service_bus_connection_string" {
  type        = string
  description = "Connection string of the Service Bus namespace."
  sensitive   = true
}
