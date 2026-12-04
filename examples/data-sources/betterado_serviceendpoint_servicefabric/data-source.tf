data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_servicefabric" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Service Fabric Connection"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_servicefabric" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "cluster_endpoint" {
  value = data.betterado_serviceendpoint_servicefabric.by_name.cluster_endpoint
}
