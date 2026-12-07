data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_identity_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "[MyProject]\\Contributors"
}

# Look identities up by key. At least one of descriptors, identity_ids,
# subject_descriptors and social_descriptors is required.
data "betterado_identities" "contributors" {
  identity_ids                  = [data.betterado_identity_group.contributors.id]
  property_names                = ["*"]
  query_membership              = "direct"
  include_restricted_visibility = true
}

output "contributor_member_descriptors" {
  value = data.betterado_identities.contributors.identities[0].members
}
