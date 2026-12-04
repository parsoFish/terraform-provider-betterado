resource "betterado_project" "example" {
  name = "Example Project"
}

# Personal access token authentication.
resource "betterado_serviceendpoint_externaltfs" "token" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example TFS Connection (token)"
  connection_url        = "https://dev.azure.com/myorganization"
  description           = "Managed by Terraform"

  auth_personal {
    personal_access_token = "00000000000000000000000000000000000000000000000000000"
  }
}

# Username and password authentication, for a TFS Project Collection.
resource "betterado_serviceendpoint_externaltfs" "basic" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example TFS Connection (basic)"
  connection_url        = "https://tfs.example.com/DefaultCollection"

  auth_basic {
    username = "username"
    password = "password"
  }
}
