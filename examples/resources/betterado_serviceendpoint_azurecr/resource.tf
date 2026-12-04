resource "betterado_project" "example" {
  name = "Example Project"
}

# A connection with a service principal you supply (manual creation).
resource "betterado_serviceendpoint_azurecr" "manual" {
  project_id                = betterado_project.example.id
  service_endpoint_name     = "Example ACR Connection"
  description               = "Managed by Terraform"
  azurecr_spn_tenantid      = "00000000-0000-0000-0000-000000000001"
  azurecr_subscription_id   = "00000000-0000-0000-0000-000000000002"
  azurecr_subscription_name = "Example Subscription"
  resource_group            = "example-rg"
  azurecr_name              = "exampleregistry"

  credentials {
    serviceprincipalid  = "00000000-0000-0000-0000-000000000003"
    serviceprincipalkey = "service-principal-key"
  }
}

# A connection that uses the managed identity of the agent.
resource "betterado_serviceendpoint_azurecr" "managed_identity" {
  project_id                             = betterado_project.example.id
  service_endpoint_name                  = "Example ACR Managed Identity"
  service_endpoint_authentication_scheme = "ManagedServiceIdentity"
  azurecr_spn_tenantid                   = "00000000-0000-0000-0000-000000000001"
  azurecr_subscription_id                = "00000000-0000-0000-0000-000000000002"
  azurecr_subscription_name              = "Example Subscription"
  resource_group                         = "example-rg"
  azurecr_name                           = "exampleregistry"
}
