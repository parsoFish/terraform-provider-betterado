# Requires a marketplace extension that contributes the "argocd" service
# endpoint type to be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_argocd" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example ArgoCD"
  url                   = "https://argocd.example.com"
  description           = "Managed by Terraform"

  authentication_token = [{
    token = "not-a-real-token"
  }]
}
