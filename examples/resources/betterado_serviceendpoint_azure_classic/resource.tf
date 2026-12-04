resource "betterado_project" "example" {
  name = "Example Project"
}

# Authenticate with a user name and password...
resource "betterado_serviceendpoint_azure_classic" "basic" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Azure Classic"
  environment           = "AzureCloud"
  subscription_id       = "00000000-0000-0000-0000-000000000000"
  subscription_name     = "Example Subscription"
  username              = "user@example.com"
  password              = "password"
}

# ...or with the management certificate from the publish settings file.
resource "betterado_serviceendpoint_azure_classic" "certificate" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Azure Classic Certificate"
  subscription_id       = "00000000-0000-0000-0000-000000000000"
  subscription_name     = "Example Subscription"
  certificate           = "management-certificate"
}
