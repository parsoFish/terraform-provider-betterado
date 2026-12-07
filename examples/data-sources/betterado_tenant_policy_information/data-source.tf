data "betterado_tenant_policy_information" "outside_tenant" {
  policy_name = "Policy.AllowOrgAccessOutsideTenant"
}

output "tenant_policy_description" {
  value = data.betterado_tenant_policy_information.outside_tenant.description
}
