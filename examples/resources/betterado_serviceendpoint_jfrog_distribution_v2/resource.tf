# Requires the JFrog marketplace extension (endpoint type jfrogDistributionService) to be
# installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_jfrog_distribution_v2" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example JFrog Distribution"
  url                   = "https://example.jfrog.io"

  authentication_token {
    token = "not-a-real-token"
  }
}
