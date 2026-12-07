data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_group" "admins" {
  project_id = data.betterado_project.example.id
  name       = "Build Administrators"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "Contributors"
}

# List all members of a group by its descriptor.
data "betterado_group_membership" "admins_membership" {
  group_descriptor = data.betterado_group.admins.descriptor
}

output "admin_members" {
  value = data.betterado_group_membership.admins_membership.members
}

# The groups a group belongs to (direction "up").
data "betterado_group_membership" "admins_parents" {
  group_descriptor = data.betterado_group.admins.descriptor
  direction        = "up"
}

output "admin_parent_groups" {
  value = data.betterado_group_membership.admins_parents.container_descriptors
}

# The memberships of several subjects in one read.
data "betterado_group_membership" "several" {
  subject_descriptors = [
    data.betterado_group.admins.descriptor,
    data.betterado_group.contributors.descriptor,
  ]
}
