data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_azure_service_bus" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Azure Service Bus Connection"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_azure_service_bus" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "queue_name" {
  value = data.betterado_serviceendpoint_azure_service_bus.by_name.queue_name
}
