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

# A betterado_serviceendpoint_azuredevops (removed in 3.0.0) is carried over, token included, by a
# moved block (Terraform 1.8 or later); org_url becomes organization_name and the token moves into
# auth_personal. Delete the old resource block:
#
# moved {
#   from = betterado_serviceendpoint_azuredevops.example
#   to   = betterado_serviceendpoint_runpipeline.example
# }
#
# Older Terraform: run `terraform state rm betterado_serviceendpoint_azuredevops.example`, then
# `terraform import betterado_serviceendpoint_runpipeline.example <project_id>/<service_endpoint_id>`.
