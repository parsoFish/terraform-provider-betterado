# The user identities of a Microsoft Entra tenant. Needs an organization backed
# by Microsoft Entra ID and a caller allowed to read identities across the domain.
data "betterado_identity_users" "tenant" {
  domain_id = "00000000-0000-0000-0000-000000000000"
}

output "tenant_user_ids" {
  value = data.betterado_identity_users.tenant.ids
}
