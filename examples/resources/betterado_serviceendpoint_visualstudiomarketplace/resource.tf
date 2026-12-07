# Requires the Visual Studio Marketplace publishing extension (endpoint type
# TFSMarketplacePublishing) to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_visualstudiomarketplace" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Marketplace"
  url                   = "https://marketplace.visualstudio.com"
  authentication_token {
    token = "personal-access-token"
  }
}
