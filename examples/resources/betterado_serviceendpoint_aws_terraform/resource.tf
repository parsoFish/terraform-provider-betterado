# Requires the AWS for Terraform extension (endpoint type AWSServiceEndpoint) to
# be installed in the organisation.
resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_aws_terraform" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example AWS for Terraform"
  access_key_id         = "AKIAEXAMPLE"
  secret_access_key     = "secret-access-key"
  region                = "us-east-1"
}
