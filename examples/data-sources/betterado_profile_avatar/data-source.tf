# Read the authenticated user's avatar.
data "betterado_profile_avatar" "me" {
  size = "small"
}

output "avatar_is_auto_generated" {
  value = data.betterado_profile_avatar.me.is_auto_generated
}
