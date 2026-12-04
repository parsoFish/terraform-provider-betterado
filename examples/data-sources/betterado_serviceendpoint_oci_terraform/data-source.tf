# Requires the extension that contributes the OCI for Terraform endpoint type
# (OracleCloudInfrastructureServiceEndpoint) to be installed in the organisation.
data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_oci_terraform" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example OCI Connection"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_oci_terraform" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "service_endpoint_id" {
  value = data.betterado_serviceendpoint_oci_terraform.by_name.service_endpoint_id
}
