data "betterado_tenant_policy" "outside_tenant" {
  policy_name = "Policy.AllowOrgAccessOutsideTenant"
}

output "outside_tenant_policy_is_set" {
  value = data.betterado_tenant_policy.outside_tenant.is_set
}
