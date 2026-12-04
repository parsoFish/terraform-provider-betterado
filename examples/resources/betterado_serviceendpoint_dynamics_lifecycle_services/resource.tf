# Requires the Dynamics Lifecycle Services marketplace extension (endpoint type
# lcsserviceendpoint) to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_dynamics_lifecycle_services" "example" {
  project_id                      = betterado_project.example.id
  service_endpoint_name           = "Example Lifecycle Services"
  authorization_endpoint          = "https://login.microsoftonline.com/organization"
  lifecycle_services_api_endpoint = "https://lcsapi.lcs.dynamics.com"
  client_id                       = "00000000-0000-0000-0000-000000000000"
  username                        = "username"
  password                        = "password"
}
