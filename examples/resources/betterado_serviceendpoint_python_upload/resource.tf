resource "betterado_project" "example" {
  name = "Example Project"
}

# A Python feed with a username and password...
resource "betterado_serviceendpoint_python_upload" "basic" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Python Upload"
  description           = "Managed by Terraform"
  url                   = "https://upload.pypi.org/legacy"
  repository_name       = "pypi"
  username              = "__token__"
  password              = "password"
}

# ...or a feed that takes a personal access token.
resource "betterado_serviceendpoint_python_upload" "token" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Python Upload (token)"
  url                   = "https://pkgs.dev.azure.com/example/_packaging/example/pypi/upload/"
  repository_name       = "example"
  personal_access_token = "token"
}
