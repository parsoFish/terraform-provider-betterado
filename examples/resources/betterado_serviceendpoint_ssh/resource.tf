resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_ssh" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example SSH Connection"
  host                  = "ssh.example.com"
  port                  = 22
  username              = "username"
  password              = "password"
  description           = "Managed by Terraform"
}
