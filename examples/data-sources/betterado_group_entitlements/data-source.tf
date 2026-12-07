# List every group entitlement of the organization.
data "betterado_group_entitlements" "all" {}

output "licensed_groups" {
  value = [
    for e in data.betterado_group_entitlements.all.entitlements : e.display_name
    if e.account_license_type == "express"
  ]
}
