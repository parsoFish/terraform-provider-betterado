resource "betterado_project" "example" {
  name = "Example Project"
}

# A service principal whose secret you supply (manual creation).
resource "betterado_serviceendpoint_azurerm" "example" {
  project_id                = betterado_project.example.id
  service_endpoint_name     = "Example AzureRM Connection"
  azurerm_spn_tenantid      = "00000000-0000-0000-0000-000000000000"
  azurerm_subscription_id   = "00000000-0000-0000-0000-000000000000"
  azurerm_subscription_name = "Example Subscription"
  credentials {
    serviceprincipalid  = "00000000-0000-0000-0000-000000000000"
    serviceprincipalkey = "client-secret"
  }
}

# A web app reached with its publish profile.
resource "betterado_serviceendpoint_azurerm" "publish_profile" {
  project_id                             = betterado_project.example.id
  service_endpoint_name                  = "Example Publish Profile Connection"
  service_endpoint_authentication_scheme = "PublishProfile"
  azurerm_spn_tenantid                   = "00000000-0000-0000-0000-000000000000"
  azurerm_subscription_name              = "Example Subscription"
  resource_id                            = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/example-rg/providers/Microsoft.Web/sites/example-app"
  publish_profile                        = var.publish_profile_xml
}

# Scoped to an Azure Machine Learning workspace.
resource "betterado_serviceendpoint_azurerm" "ml_workspace" {
  project_id                    = betterado_project.example.id
  service_endpoint_name         = "Example ML Workspace Connection"
  azurerm_spn_tenantid          = "00000000-0000-0000-0000-000000000000"
  azurerm_subscription_id       = "00000000-0000-0000-0000-000000000000"
  azurerm_subscription_name     = "Example Subscription"
  resource_group                = "example-rg"
  azurerm_ml_workspace_name     = "example-workspace"
  azurerm_ml_workspace_location = "westeurope"
  credentials {
    serviceprincipalid  = "00000000-0000-0000-0000-000000000000"
    serviceprincipalkey = "client-secret"
  }
}

variable "publish_profile_xml" {
  type        = string
  description = "Content of the web app publish profile file."
  sensitive   = true
}
