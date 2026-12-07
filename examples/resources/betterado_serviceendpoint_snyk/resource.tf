resource "betterado_project" "example" {
  name = "Example Project"
}

# The connection type (SnykAuth) is contributed by the Snyk marketplace
# extension, which must be installed in the organization.
resource "betterado_serviceendpoint_snyk" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Snyk"
  description           = "Managed by Terraform"
  server_url            = "https://snyk.io/"
  api_token             = "00000000-0000-0000-0000-000000000000"
}
