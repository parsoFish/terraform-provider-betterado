# GitHub Enterprise Server service connection using a Personal Access Token (PAT).
# Exactly one of personal_access_token, oauth_configuration_id or username (with
# password) authenticates the connection.
resource "betterado_serviceendpoint_github_enterprise" "example" {
  project_id            = var.project_id
  service_endpoint_name = "my-github-enterprise"
  url                   = "https://github.example.com"
  personal_access_token = var.github_enterprise_pat
  description           = "GitHub Enterprise connection via PAT"
}

# The same server with a self-signed certificate, authenticated by username and password.
resource "betterado_serviceendpoint_github_enterprise" "basic" {
  project_id             = var.project_id
  service_endpoint_name  = "my-github-enterprise-basic"
  url                    = "https://github.internal.example.com"
  username               = "ci-user"
  password               = var.github_enterprise_password
  accept_untrusted_certs = true
}

variable "project_id" {
  type = string
}
variable "github_enterprise_pat" {
  type      = string
  sensitive = true
}
variable "github_enterprise_password" {
  type      = string
  sensitive = true
}
