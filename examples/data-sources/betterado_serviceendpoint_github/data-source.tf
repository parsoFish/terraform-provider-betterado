data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_github" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example GitHub Connection"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_github" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

# Non-secret values are readable: the description, the authorization scheme
# and, for an OAuth connection, the OAuth configuration ID.
output "github_authorization_scheme" {
  value = data.betterado_serviceendpoint_github.by_name.authorization.scheme
}
