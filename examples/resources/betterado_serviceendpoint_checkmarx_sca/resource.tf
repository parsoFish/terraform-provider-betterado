# Requires the Checkmarx SCA marketplace extension (endpoint type SCA-Endpoint)
# to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_checkmarx_sca" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Checkmarx SCA"
  server_url            = "https://api-sca.checkmarx.net"
  access_control_url    = "https://platform.checkmarx.net"
  web_app_url           = "https://sca.checkmarx.net"
  account               = "account"
  username              = "username"
  password              = "password"
  team                  = "team"
}
