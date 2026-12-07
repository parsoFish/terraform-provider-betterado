data "betterado_project" "example" {
  name = "ExampleProject"
}

variable "service_bus_connection_string" {
  type      = string
  sensitive = true
}

# Send a message to a Service Bus topic when a pipeline run changes state.
resource "betterado_servicehook_azure_service_bus_service_bus_topic_send" "pipeline_runs" {
  publisher_id = "pipelines"
  event_type   = "ms.vss-pipelines.run-state-changed-event"

  connection_string = var.service_bus_connection_string
  topic_name        = "pipeline-runs"

  # Leave these unset to send everything, serialized for a .NET receiver.
  bypass_serializer         = true
  resource_details_to_send  = "minimal"
  messages_to_send          = "text"
  detailed_messages_to_send = "none"
  business_justification    = "Feeds the pipeline dashboard."

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }
}

# Release events are published by `rm`; the provider reaches them on the release host.
resource "betterado_servicehook_azure_service_bus_service_bus_topic_send" "releases" {
  publisher_id = "rm"
  event_type   = "ms.vss-release.release-created-event"

  connection_string = var.service_bus_connection_string
  topic_name        = "releases"
}
