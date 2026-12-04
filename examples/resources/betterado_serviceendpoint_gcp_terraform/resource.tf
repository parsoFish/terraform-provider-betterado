resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_gcp_terraform" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example GCP Terraform Service Connection"
  description           = "Managed by Terraform"
  private_key           = "-----BEGIN PRIVATE KEY-----\nexample\n-----END PRIVATE KEY-----\n"
  token_uri             = "https://oauth2.googleapis.com/token"
  gcp_project_id        = "example-gcp-project"
  client_email          = "service-account@example-gcp-project.iam.gserviceaccount.com"
  scope                 = "https://www.googleapis.com/auth/cloud-platform"
}
