# Every group the identity belongs to.
data "betterado_identity_member_of" "user" {
  member_id        = "00000000-0000-0000-0000-000000000000"
  query_membership = "Expanded"
}

# Check one group.
data "betterado_identity_member_of" "check" {
  member_id    = "00000000-0000-0000-0000-000000000000"
  container_id = "11111111-1111-1111-1111-111111111111"
}

output "group_descriptors" {
  value = data.betterado_identity_member_of.user.member_of
}

output "in_group" {
  value = data.betterado_identity_member_of.check.is_member_of
}
