# Requires the JFrog marketplace extension (endpoint type jfrogDistributionService) to be
# installed in the organisation.
data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_jfrog_distribution_v2" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Connection"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_jfrog_distribution_v2" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "service_endpoint_id" {
  value = data.betterado_serviceendpoint_jfrog_distribution_v2.by_name.service_endpoint_id
}
