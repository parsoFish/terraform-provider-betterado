# Look up an identity user by name (using the default General search filter).
data "betterado_identity_user" "example" {
  name = "john.doe@example.com"
}

output "user_descriptor" {
  value = data.betterado_identity_user.example.descriptor
}

# Look up a user by its mail address.
data "betterado_identity_user" "by_mail" {
  name          = "john.doe@example.com"
  search_filter = "MailAddress"
}

# Look up an Azure DevOps group and read its direct membership.
data "betterado_identity_user" "admins" {
  name             = "Project Collection Administrators"
  search_filter    = "LocalGroupName"
  query_membership = "direct"
}

output "admin_member_ids" {
  value = data.betterado_identity_user.admins.member_ids
}
