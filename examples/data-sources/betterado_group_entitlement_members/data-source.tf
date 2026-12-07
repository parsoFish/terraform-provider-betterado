resource "betterado_group_entitlement" "example" {
  display_name         = "Contoso Web Developers"
  account_license_type = "express"
}

data "betterado_group_entitlement_members" "example" {
  group_id = betterado_group_entitlement.example.id
}

output "member_licenses" {
  value = {
    for m in data.betterado_group_entitlement_members.example.members :
    m.user.principal_name => m.account_license_type
  }
}
