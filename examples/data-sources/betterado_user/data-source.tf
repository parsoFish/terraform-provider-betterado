# List the Microsoft-account users of the organisation, then look one up by descriptor.
data "betterado_users" "msa" {
  origin = "msa"
}

data "betterado_user" "example" {
  descriptor = tolist(data.betterado_users.msa.users)[0].descriptor
}

output "user_principal_name" {
  value = data.betterado_user.example.principal_name
}

# The storage key other Azure DevOps APIs take for a user.
output "user_storage_key" {
  value = data.betterado_user.example.user_id
}

# The identity-descriptor form that betterado_feed_permission takes.
output "user_legacy_descriptor" {
  value = data.betterado_user.example.legacy_descriptor
}
