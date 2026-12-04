# Bitbucket Cloud service connection using an Atlassian email and API token.
resource "betterado_serviceendpoint_bitbucket" "example" {
  project_id            = var.project_id
  service_endpoint_name = "my-bitbucket"
  email                 = "me@example.com"
  api_token             = var.bitbucket_api_token
  description           = "Bitbucket connection"
}

# Bitbucket Cloud service connection using a Bitbucket OAuth configuration.
resource "betterado_serviceendpoint_bitbucket" "oauth" {
  project_id             = var.project_id
  service_endpoint_name  = "my-bitbucket-oauth"
  oauth_configuration_id = var.bitbucket_oauth_configuration_id
}

# Legacy username and app password. Azure DevOps withdrew this scheme in June 2026.
resource "betterado_serviceendpoint_bitbucket" "legacy" {
  project_id            = var.project_id
  service_endpoint_name = "my-bitbucket-legacy"
  username              = "myuser"
  password              = var.bitbucket_app_password
}

variable "project_id" {
  type = string
}
variable "bitbucket_api_token" {
  type      = string
  sensitive = true
}
variable "bitbucket_oauth_configuration_id" {
  type = string
}
variable "bitbucket_app_password" {
  type      = string
  sensitive = true
}
