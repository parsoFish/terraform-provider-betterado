resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_serviceendpoint_subversion" "example" {
  project_id             = betterado_project.example.id
  service_endpoint_name  = "Example Subversion"
  description            = "Managed by Terraform"
  url                    = "svn://svnserver:3690/repositories/myrepo"
  realm_name             = "My Realm"
  accept_untrusted_certs = false
  username               = "username"
  password               = "password"
}
