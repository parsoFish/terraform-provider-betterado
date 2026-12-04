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
