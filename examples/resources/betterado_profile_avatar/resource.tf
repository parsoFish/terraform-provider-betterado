# Set the authenticated user's avatar from a local image.
resource "betterado_profile_avatar" "me" {
  value = filebase64("${path.module}/avatar.png")
}
