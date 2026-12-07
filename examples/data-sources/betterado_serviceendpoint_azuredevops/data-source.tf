# Deprecated, like the resource: use betterado_serviceendpoint_runpipeline instead.
data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_azuredevops" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Azure DevOps"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_azuredevops" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "org_url" {
  value = data.betterado_serviceendpoint_azuredevops.by_name.org_url
}
