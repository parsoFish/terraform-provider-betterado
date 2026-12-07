# Turn third-party application access via OAuth off for the whole organization.
# For a Policy.Disallow* policy, true means "disallowed".
resource "betterado_organization_policy" "no_oauth" {
  policy_name = "Policy.DisallowOAuthAuthentication"
  value       = true
}
