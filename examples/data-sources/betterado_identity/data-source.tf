resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_group" "example" {
  scope        = betterado_project.example.id
  display_name = "fabrikam-reviewers"
}

# Read an identity by its Graph subject descriptor. An identity id, a legacy
# descriptor or a social descriptor work the same way: give exactly one key.
data "betterado_identity" "example" {
  subject_descriptor = betterado_group.example.descriptor
}

# Read it by id, with its direct members and every property.
data "betterado_identity" "with_members" {
  id                = data.betterado_identity.example.id
  query_membership  = "Direct"
  properties_filter = "*"
}

output "identity_descriptor" {
  value = data.betterado_identity.example.descriptor
}

output "identity_members" {
  value = data.betterado_identity.with_members.members
}
