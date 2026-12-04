data "betterado_project" "example" {
  name = "Example Project"
}

# An npm registry with an access token.
resource "betterado_serviceendpoint_npm" "token" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example npm (token)"
  description           = "Managed by Terraform"
  url                   = "https://registry.npmjs.org/"
  access_token          = var.npm_access_token
}

# An npm registry with a user name and password, for example an Azure Artifacts feed.
resource "betterado_serviceendpoint_npm" "basic" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example npm (username and password)"
  url                   = "https://pkgs.dev.azure.com/example/_packaging/feed/npm/registry/"
  username              = "example"
  password              = var.npm_password
}

variable "npm_access_token" {
  type      = string
  sensitive = true
}

variable "npm_password" {
  type      = string
  sensitive = true
}
