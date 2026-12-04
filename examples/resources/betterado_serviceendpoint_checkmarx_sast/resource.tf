# Requires the Checkmarx SAST marketplace extension (endpoint type Checkmarx-Endpoint)
# to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_checkmarx_sast" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Checkmarx SAST"
  server_url            = "https://sast.example.com"
  username              = "username"
  password              = "password"
  team                  = "team"
  preset                = "preset"
}
