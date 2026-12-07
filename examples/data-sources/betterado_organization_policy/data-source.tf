data "betterado_organization_policy" "public_projects" {
  policy_name = "Policy.AllowAnonymousAccess"
}

output "public_projects_allowed" {
  value = data.betterado_organization_policy.public_projects.effective_value
}
