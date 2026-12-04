resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_openshift" "example" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example OpenShift Connection"
  server_url            = "https://openshift.example.com"
  description           = "Managed by Terraform"

  auth_basic {
    username = "username"
    password = "password"
  }
}
