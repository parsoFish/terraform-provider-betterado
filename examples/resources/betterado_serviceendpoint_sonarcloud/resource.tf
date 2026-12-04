resource "betterado_project" "example" {
  name = "Example Project"
}

# The connection type (sonarcloud) is contributed by the SonarCloud marketplace
# extension, which must be installed in the organization.
resource "betterado_serviceendpoint_sonarcloud" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example SonarCloud"
  description           = "Managed by Terraform"
  token                 = "0000000000000000000000000000000000000000"
}
