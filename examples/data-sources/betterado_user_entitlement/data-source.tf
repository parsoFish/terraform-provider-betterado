# Look a user entitlement up by its principal name...
data "betterado_user_entitlement" "by_name" {
  principal_name = "user@example.com"
}

# ...or by its ID.
data "betterado_user_entitlement" "by_id" {
  id = "00000000-0000-0000-0000-000000000000"
}

output "license" {
  value = data.betterado_user_entitlement.by_name.license_display_name
}
