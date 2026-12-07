# An organization policy is imported by its name. Destroying an imported policy
# stops managing it and leaves its value as it is.
terraform import betterado_organization_policy.no_oauth Policy.DisallowOAuthAuthentication
