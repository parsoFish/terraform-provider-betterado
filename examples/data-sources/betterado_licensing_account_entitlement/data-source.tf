# The licence of the identity the provider authenticates as
data "betterado_licensing_account_entitlement" "me" {
  me = true
}

# The licence of one user, by user id
data "betterado_licensing_account_entitlement" "user" {
  user_id = data.betterado_licensing_account_entitlement.me.user_id
}

output "my_license" {
  value = data.betterado_licensing_account_entitlement.me.license
}

output "my_service_level" {
  value = data.betterado_licensing_account_entitlement.me.rights.level
}
