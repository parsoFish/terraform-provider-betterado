# A tenant policy is imported by its name. Destroying an imported policy
# stops managing it and leaves its value as it is.
terraform import betterado_tenant_policy.outside_tenant Policy.AllowOrgAccessOutsideTenant
