data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_kubernetes" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Kubernetes"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_kubernetes" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "authorization_type" {
  value = data.betterado_serviceendpoint_kubernetes.by_name.authorization_type
}
