data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_serviceendpoint_azurerm" "example" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example AzureRM Connection"
}

output "azurerm_endpoint_description" {
  value = data.betterado_serviceendpoint_azurerm.example.description
}
