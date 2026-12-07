# Deprecated: use betterado_serviceendpoint_runpipeline instead.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_azuredevops" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Azure DevOps"
  org_url               = "https://dev.azure.com/example"
  release_api_url       = "https://vsrm.dev.azure.com/example"
  personal_access_token = "personal-access-token"
}
