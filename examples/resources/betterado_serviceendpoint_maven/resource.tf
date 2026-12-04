resource "betterado_project" "example" {
  name = "Example Project"
}

# Exactly one of authentication_token or authentication_basic is required.
resource "betterado_serviceendpoint_maven" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Maven"
  url                   = "https://repo.example.com/maven"
  repository_id         = "example-repository"

  authentication_token {
    token = "token"
  }
}
