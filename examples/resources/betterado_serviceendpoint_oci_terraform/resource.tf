resource "betterado_project" "example" {
  name = "Example Project"
}

# Requires the extension that contributes the OCI for Terraform endpoint type
# (OracleCloudInfrastructureServiceEndpoint) to be installed in the organisation.
resource "betterado_serviceendpoint_oci_terraform" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example OCI Connection"
  description           = "Managed by Terraform"
  user                  = "ocid1.user.oc1..example"
  tenancy               = "ocid1.tenancy.oc1..example"
  region                = "us-ashburn-1"
  fingerprint           = "aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99"
  private_key           = var.oci_api_private_key
}

variable "oci_api_private_key" {
  type        = string
  description = "PEM content of the OCI API signing key."
  sensitive   = true
}
