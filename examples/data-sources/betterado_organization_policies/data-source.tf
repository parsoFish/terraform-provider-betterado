data "betterado_organization_policies" "access" {
  policy_names = [
    "Policy.DisallowOAuthAuthentication",
    "Policy.DisallowSecureShell",
    "Policy.AllowAnonymousAccess",
  ]
}

output "policies_following_their_default" {
  value = [for p in data.betterado_organization_policies.access.policies : p.name if p.is_value_undefined]
}
