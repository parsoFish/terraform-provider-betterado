resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_azure_service_bus" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Azure Service Bus Connection"
  description           = "Managed by Terraform"
  connection_string     = "Endpoint=sb://example.servicebus.windows.net/;SharedAccessKeyName=send;SharedAccessKey=changeme"
  queue_name            = "example-queue"
}
