# Requires the Nexus IQ marketplace extension (endpoint type
# NexusIqServiceConnection) to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_nexus" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Nexus IQ"
  url                   = "https://nexus.example.com"
  username              = "username"
  password              = "password"
}
