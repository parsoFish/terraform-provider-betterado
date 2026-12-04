# Requires the Visual Studio Marketplace publishing extension (endpoint type
# TFSMarketplacePublishing) to be installed in the organisation.
data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_visualstudiomarketplace" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example Marketplace"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_visualstudiomarketplace" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "url" {
  value = data.betterado_serviceendpoint_visualstudiomarketplace.by_name.url
}
