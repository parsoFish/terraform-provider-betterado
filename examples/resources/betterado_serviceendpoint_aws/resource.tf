# Requires the AWS Toolkit for Azure DevOps extension (endpoint type AWS) to be
# installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_aws" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example AWS"
  description           = "Managed by Terraform"
  access_key_id         = "AKIAEXAMPLEEXAMPLE"
  secret_access_key     = "not-a-real-secret"
  role_to_assume        = "arn:aws:iam::123456789012:role/example"
  role_session_name     = "azure-devops"
}
