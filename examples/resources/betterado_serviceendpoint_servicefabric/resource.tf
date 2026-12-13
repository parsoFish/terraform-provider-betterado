resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_servicefabric" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Service Fabric Connection"
  description           = "Managed by Terraform"
  cluster_endpoint      = "tcp://cluster.example.com:19000"

  # Exactly one of certificate, azure_active_directory or none.
  certificate {
    server_certificate_lookup     = "Thumbprint"
    server_certificate_thumbprint = "0123456789ABCDEF0123456789ABCDEF01234567"
    client_certificate            = var.client_certificate_base64
    client_certificate_password   = "password"
  }
}

variable "client_certificate_base64" {
  type        = string
  description = "Base64-encoded content of the client certificate (.pfx)."
  sensitive   = true
}
