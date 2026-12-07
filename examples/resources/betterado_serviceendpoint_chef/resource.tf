resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_chef" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Chef Connection"
  description           = "Managed by Terraform"
  url                   = "https://chef.example.com/organizations/example"
  username              = "node-name"
  password              = file("client.pem")
}
