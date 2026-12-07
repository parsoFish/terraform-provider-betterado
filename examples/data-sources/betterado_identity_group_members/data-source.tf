data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_identity_group" "admins" {
  project_id = data.betterado_project.example.id
  name       = "[MyProject]\\Project Administrators"
}

# Every member of the group, including members of nested groups.
data "betterado_identity_group_members" "admins" {
  container_id     = data.betterado_identity_group.admins.id
  query_membership = "Expanded"
}

# Check one identity.
data "betterado_identity_group_members" "check" {
  container_id = data.betterado_identity_group.admins.id
  member_id    = "00000000-0000-0000-0000-000000000000"
}

output "admin_descriptors" {
  value = data.betterado_identity_group_members.admins.members
}

output "is_admin" {
  value = data.betterado_identity_group_members.check.is_member
}
