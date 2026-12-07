resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_generic" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Generic Connection"
  server_url            = "https://some-server.example.com"
  username              = "username"
  password              = "password"
  description           = "Managed by Terraform"
}
