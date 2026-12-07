data "betterado_group_entitlements" "all" {}

# Look up the licence rules of every group that has an entitlement, in one call.
# Groups without a rule are left out of "rules".
data "betterado_group_licensing_rules" "example" {
  subject_descriptors = [
    for e in data.betterado_group_entitlements.all.entitlements : e.descriptor
  ]
}

output "rule_licenses" {
  value = {
    for r in data.betterado_group_licensing_rules.example.rules : r.subject_descriptor => r.license
  }
}
