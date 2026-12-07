# Every licence in the organization
data "betterado_licensing_account_entitlements" "all" {}

# The licences whose user name matches a filter
data "betterado_licensing_account_entitlements" "jane" {
  filter = "name eq 'jane'"
}

output "licensed_users" {
  value = [for e in data.betterado_licensing_account_entitlements.all.entitlements : e.user.unique_name]
}

output "pending_users" {
  value = [for e in data.betterado_licensing_account_entitlements.all.entitlements : e.user.unique_name if e.status == "pending"]
}
