resource "betterado_serviceendpoint_oauth_configuration" "example" {
  name          = "Example GitHub Enterprise OAuth app"
  endpoint_type = "githubenterprise"
  url           = "https://github.example.com"
  client_id     = "oauth-app-client-id"
  client_secret = "oauth-app-client-secret"
}
