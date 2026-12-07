# Look up the authenticated user's profile
data "betterado_profile" "me" {
  id = "me"
}

output "display_name" {
  value = data.betterado_profile.me.display_name
}

# Request only some core attributes, or none at all
data "betterado_profile" "basic" {
  id      = "me"
  details = false
}

data "betterado_profile" "email_only" {
  id                     = "me"
  core_attributes_filter = "Email"
}

output "country" {
  value = data.betterado_profile.me.country_name
}

output "core_attribute_names" {
  value = keys(data.betterado_profile.me.core_attributes)
}

# The resolved profile GUID, and the parts of the avatar
data "betterado_profile" "details" {
  id = "me"
}

output "profile_id" {
  value = data.betterado_profile.details.profile_id
}

output "avatar_is_auto_generated" {
  value = data.betterado_profile.details.avatar_is_auto_generated
}

# Pass the request options through to the service
data "betterado_profile" "with_options" {
  id              = "me"
  with_attributes = true
  partition       = "Core"
}
