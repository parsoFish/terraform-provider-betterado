# Requires the Octopus Deploy marketplace extension (endpoint type
# OctopusEndpoint) to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_octopusdeploy" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Octopus Deploy"
  url                   = "https://octopus.example.com"
  api_key               = "API-0000000000000000000000000000"
  ignore_ssl_error      = false
}
