resource "betterado_group_entitlement" "example" {
  display_name         = "MyTeamGroup"
  account_license_type = "express"
}

# Read the entitlement back by id, for example to assert the licence rule applied.
data "betterado_group_entitlement" "example" {
  id = betterado_group_entitlement.example.id
}

output "licence_rule_status" {
  value = data.betterado_group_entitlement.example.status
}
