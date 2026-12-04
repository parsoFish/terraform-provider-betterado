# Requires the JFrog Artifactory extension (endpoint type artifactoryService) to be
# installed in the organisation.
data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_artifactory" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Artifactory"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_artifactory" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "url" {
  value = data.betterado_serviceendpoint_artifactory.by_name.url
}
