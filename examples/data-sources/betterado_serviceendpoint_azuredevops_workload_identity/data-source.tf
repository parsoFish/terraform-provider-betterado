data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_azuredevops_workload_identity" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Azure DevOps Workload Identity"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_azuredevops_workload_identity" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "workload_identity_federation_issuer" {
  value = data.betterado_serviceendpoint_azuredevops_workload_identity.by_name.workload_identity_federation_issuer
}
