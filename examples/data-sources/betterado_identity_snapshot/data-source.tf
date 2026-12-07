variable "identity_scope_id" {
  description = "The UUID of the identity scope to snapshot. A project's identity scope is not its project ID."
  type        = string
}

data "betterado_identity_snapshot" "example" {
  scope_id = var.identity_scope_id
}

output "scope_name" {
  value = data.betterado_identity_snapshot.example.scopes[0].name
}

output "group_names" {
  value = [for g in data.betterado_identity_snapshot.example.groups : g.name]
}

output "active_membership_count" {
  value = length([for m in data.betterado_identity_snapshot.example.memberships : m if m.active])
}
