# Simulate an Azure Container Registry push. The action and the
# azurecontainerregistry publisher are served by the release host
# (vsrm.dev.azure.com); the provider selects it from the publisher.
resource "betterado_servicehook_vso_simulate_acr_push" "example" {
  publisher_id = "azurecontainerregistry"
  event_type   = "acr.push"

  publisher_inputs = {
    registry           = "example.azurecr.io"
    location           = "westeurope"
    repository         = "example/app"
    connectedServiceId = "00000000-0000-0000-0000-000000000000"
  }

  business_justification = "Exercise the container registry trigger"
}
