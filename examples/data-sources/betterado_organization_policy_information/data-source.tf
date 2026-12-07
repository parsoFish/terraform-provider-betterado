data "betterado_organization_policy_information" "anonymous_access" {
  policy_name = "Policy.AllowAnonymousAccess"
}

output "policy_description" {
  value = data.betterado_organization_policy_information.anonymous_access.description
}
