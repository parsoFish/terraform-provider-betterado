# Requires the JFrog Artifactory extension (endpoint type artifactoryService) to be
# installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_artifactory" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Artifactory"
  url                   = "https://artifactory.example.com"
  authentication_token {
    token = "access-token"
  }
}
