# Create, or bind to, an organization identity from a claims source identity.
# The Identity API cannot delete an identity: destroying this resource only
# removes it from state.
resource "betterado_identity_claims" "example" {
  source_descriptor     = "Microsoft.IdentityModel.Claims.ClaimsIdentity;00000000-0000-0000-0000-000000000000\\someone@example.com"
  provider_display_name = "Someone Example"
  account               = "someone@example.com"
  mail                  = "someone@example.com"
}

output "identity_id" {
  value = betterado_identity_claims.example.id
}
