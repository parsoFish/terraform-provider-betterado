data "betterado_project" "example" {
  name = "MyProject"
}

# A parent group the new group joins when it is created.
resource "betterado_group" "parent" {
  scope        = data.betterado_project.example.id
  display_name = "my-parent-group"
}

# Create a custom group scoped to a project.
resource "betterado_group" "example" {
  scope        = data.betterado_project.example.id
  display_name = "my-custom-group"
  description  = "A custom group managed by Terraform."

  # Only the groups listed here are managed; memberships the service adds on
  # its own, and memberships managed by betterado_group_membership, are left alone.
  member_of = [betterado_group.parent.descriptor]
}

output "group_descriptor" {
  value = betterado_group.example.descriptor
}
