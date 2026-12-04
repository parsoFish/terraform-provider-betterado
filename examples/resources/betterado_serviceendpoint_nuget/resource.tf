resource "betterado_project" "example" {
  name = "Example Project"
}

# Exactly one authentication method: api_key, personal_access_token,
# or username together with password.
resource "betterado_serviceendpoint_nuget" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example NuGet Connection"
  feed_url              = "https://api.nuget.org/v3/index.json"
  api_key               = "00000000-0000-0000-0000-000000000000"
  description           = "Managed by Terraform"
}
