resource "betterado_project" "example" {
  name = "Example Project"
}

# object_id, service_principal_id and tenant_id come from an existing app
# registration or user-assigned managed identity in Microsoft Entra ID. Create
# a federated credential on it from the issuer and subject the service connection
# reports.
resource "betterado_serviceendpoint_azuredevops_workload_identity" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Azure DevOps Workload Identity"
  object_id             = "00000000-0000-0000-0000-000000000001"
  service_principal_id  = "00000000-0000-0000-0000-000000000002"
  tenant_id             = "00000000-0000-0000-0000-000000000003"
}

output "federated_credential_issuer" {
  value = betterado_serviceendpoint_azuredevops_workload_identity.example.workload_identity_federation_issuer
}

output "federated_credential_subject" {
  value = betterado_serviceendpoint_azuredevops_workload_identity.example.workload_identity_federation_subject
}
