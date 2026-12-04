resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_appcenter" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example App Center"
  api_token             = "app-center-api-token"
}
