data "betterado_project" "example" {
  name = "MyProject"
}

# A group the user joins when it is added to the organisation.
resource "betterado_group" "example" {
  scope        = data.betterado_project.example.id
  display_name = "my-group"
}

# Add an existing Entra ID or Microsoft account identity to the organisation by
# its mail address. Alternatives: principal_name (the UPN), or origin_id with
# origin (the object id in its origin). Destroying the resource removes the user
# from the organisation. It assigns no licence; see betterado_user_entitlement.
resource "betterado_user" "example" {
  mail_address = "jamal.hartnett@contoso.com"

  # Only the groups listed here are managed.
  member_of = [betterado_group.example.descriptor]
}

# After a tenant switch, map the user to its new identity: it keeps its
# descriptor and its permissions. Drop mail_address when adding update_mapping,
# and apply it to a user that already exists.
#
# resource "betterado_user" "example" {
#   update_mapping = {
#     principal_name = "jamal.hartnett@fabrikam.com"
#   }
# }

output "user_descriptor" {
  value = betterado_user.example.descriptor
}
