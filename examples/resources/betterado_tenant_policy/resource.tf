# Set a tenant policy of the Microsoft Entra tenant that backs the organization.
# This needs a tenant administrator and an organization connected to the tenant.
resource "betterado_tenant_policy" "outside_tenant" {
  policy_name = "Policy.AllowOrgAccessOutsideTenant"
  value       = false
}
