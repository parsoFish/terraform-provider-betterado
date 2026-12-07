# Creates a framework identity. The service has no route to delete it: destroying
# the resource only removes it from Terraform state.
resource "betterado_identity_service" "example" {
  display_name  = "Contoso Web Build Service"
  identifier    = "contoso-web-build"
  identity_type = "serviceIdentity"
  role          = "Contributor"
}
