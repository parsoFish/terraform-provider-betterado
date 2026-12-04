resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_oauth_configuration" "example" {
  name          = "Example GitHub Enterprise Cloud OAuth app"
  endpoint_type = "githubproximapipelines"
  url           = "https://example.ghe.com"
  client_id     = "oauth-app-client-id"
  client_secret = "oauth-app-client-secret"
}

# The OAuth grant itself is completed interactively in Azure DevOps.
resource "betterado_serviceendpoint_github_enterprise_cloud" "example" {
  project_id             = betterado_project.example.id
  service_endpoint_name  = "Example GitHub Enterprise Cloud Connection"
  description            = "Managed by Terraform"
  url                    = "https://example.ghe.com"
  oauth_configuration_id = betterado_serviceendpoint_oauth_configuration.example.id
}
