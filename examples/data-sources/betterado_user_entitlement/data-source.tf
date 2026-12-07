# Look a user entitlement up by its principal name...
data "betterado_user_entitlement" "by_name" {
  principal_name = "user@example.com"
}

# ...by its ID...
data "betterado_user_entitlement" "by_id" {
  id = "00000000-0000-0000-0000-000000000000"
}

# ...or by the user's graph descriptor.
data "betterado_user_entitlement" "by_descriptor" {
  descriptor = "aad.00000000-0000-0000-0000-000000000000"
}

output "license" {
  value = data.betterado_user_entitlement.by_name.license_display_name
}

output "rights_level" {
  value = data.betterado_user_entitlement.by_name.account_entitlement.rights_level
}
