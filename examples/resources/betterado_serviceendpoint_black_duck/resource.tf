# Requires the Black Duck marketplace extension (endpoint type blackducksca)
# to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_black_duck" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Black Duck"
  server_url            = "https://blackduck.example.com"
  api_token             = "token"
}
