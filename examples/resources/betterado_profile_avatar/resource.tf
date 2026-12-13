# Set the authenticated user's avatar from a local image.
resource "betterado_profile_avatar" "me" {
  value = var.avatar_base64
}

variable "avatar_base64" {
  type        = string
  description = "Base64-encoded PNG or JPEG image."
}
