data "betterado_project" "example" {
  name = "MyProject"
}

# Every identity (groups, users, service identities) inside the project scope.
data "betterado_identity_scope_identities" "project" {
  scope_id = data.betterado_project.example.id
}

output "group_names" {
  value = [for i in data.betterado_identity_scope_identities.project.identities : i.display_name if i.is_container]
}
