data "betterado_user_entitlements" "basic" {
  filter   = "licenseId eq 'Account-Express'"
  order_by = "name asc"
  select   = "projects"
}

output "basic_users" {
  value = [for e in data.betterado_user_entitlements.basic.entitlements : e.member.principal_name]
}
