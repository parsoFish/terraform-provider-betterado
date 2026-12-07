data "betterado_project" "example" {
  name = "MyProject"
}

resource "betterado_group" "example" {
  scope        = data.betterado_project.example.id
  display_name = "my-automation-group"
}

# Add a Microsoft Entra service principal to the organization. The organization
# must be backed by Microsoft Entra ID. Destroying the resource disables the
# service principal again.
resource "betterado_service_principal" "example" {
  # The object id of the service principal in Microsoft Entra ID.
  origin_id = "00000000-0000-0000-0000-000000000000"

  # Optional: the groups the service principal joins. Only the groups listed
  # here are managed; other memberships are left alone.
  member_of = [betterado_group.example.descriptor]
}
