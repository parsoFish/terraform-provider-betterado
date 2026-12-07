data "betterado_group" "example" {
  name = "Project Collection Administrators"
}

# Whether the subject is active or inactive.
data "betterado_membership_state" "example" {
  descriptor = data.betterado_group.example.descriptor
}

output "group_is_active" {
  value = data.betterado_membership_state.example.active
}
