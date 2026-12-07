resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_dockerregistry" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Docker Registry Connection"
  description           = "Managed by Terraform"
  docker_registry       = "https://index.docker.io/v1/"
  docker_username       = "username"
  docker_email          = "user@example.com"
  docker_password       = "password"
  registry_type         = "DockerHub"
}
