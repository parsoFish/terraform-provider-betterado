resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_dockerhost" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Docker Host Connection"
  description           = "Managed by Terraform"
  url                   = "tcp://docker.example.com:2376"
  ca_certificate        = file("ca.pem")
  client_certificate    = file("cert.pem")
  client_key            = file("key.pem")
}
