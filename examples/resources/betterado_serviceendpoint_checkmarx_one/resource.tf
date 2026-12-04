# Requires the Checkmarx One marketplace extension (endpoint type CheckmarxASTService)
# to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_checkmarx_one" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Checkmarx One"
  server_url            = "https://ast.checkmarx.net"
  client_id             = "client-id"
  client_secret         = "client-secret"
  authorization_url     = "https://iam.checkmarx.net"
}
