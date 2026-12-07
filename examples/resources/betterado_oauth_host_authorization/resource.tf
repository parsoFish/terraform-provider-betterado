# Authorize the organization for an OAuth app registration: the registration
# is created with betterado_oauth_app_registration or already exists.
resource "betterado_oauth_host_authorization" "example" {
  registration_id = "00000000-0000-0000-0000-000000000001"
}
