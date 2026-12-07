resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_runpipeline" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Run Pipeline Connection"
  organization_name     = "example-org"
  description           = "Managed by Terraform"

  auth_personal {
    personal_access_token = "personal-access-token"
  }
}
