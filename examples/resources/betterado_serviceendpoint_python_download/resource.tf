resource "betterado_project" "example" {
  name = "Example Project"
}

# A Python feed with a username and password...
resource "betterado_serviceendpoint_python_download" "basic" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Python Download"
  description           = "Managed by Terraform"
  url                   = "https://pypi.example.com/simple"
  username              = "username"
  password              = "password"
}

# ...or a feed that takes a personal access token (Azure Artifacts, for instance).
resource "betterado_serviceendpoint_python_download" "token" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Python Download (token)"
  url                   = "https://pkgs.dev.azure.com/example/_packaging/example/pypi/simple/"
  personal_access_token = "token"
}
