data "betterado_project" "example" {
  name = "MyProject"
}

# Look up an identity group by name within a project. The name is matched
# case-insensitively; provider_display_name returns the canonical spelling.
data "betterado_identity_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "[MyProject]\\Contributors"
}

output "contributors_descriptor" {
  value = data.betterado_identity_group.contributors.descriptor
}

# Read the direct membership of a group, and the identity property bag.
data "betterado_identity_group" "build_admins" {
  project_id       = data.betterado_project.example.id
  name             = "[MyProject]\\Build Administrators"
  query_membership = "direct"
  property_names   = ["*"]
}

output "build_admins_member_of" {
  value = data.betterado_identity_group.build_admins.member_of
}

output "build_admins_scope_type" {
  value = data.betterado_identity_group.build_admins.properties["ScopeType"]
}
