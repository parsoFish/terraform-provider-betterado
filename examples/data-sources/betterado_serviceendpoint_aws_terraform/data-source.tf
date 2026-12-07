# Requires the AWS for Terraform extension (endpoint type AWSServiceEndpoint) to be
# installed in the organisation.
data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_aws_terraform" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example AWS for Terraform"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_aws_terraform" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "region" {
  value = data.betterado_serviceendpoint_aws_terraform.by_name.region
}
