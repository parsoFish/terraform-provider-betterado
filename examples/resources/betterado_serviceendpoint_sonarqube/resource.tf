resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_sonarqube" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example SonarQube Connection"
  url                   = "https://sonarqube.example.com"
  token                 = "0000000000000000000000000000000000000000"
  description           = "Managed by Terraform"
}
