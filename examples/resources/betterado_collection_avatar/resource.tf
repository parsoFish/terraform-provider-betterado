resource "betterado_collection_avatar" "example" {
  value = var.organization_avatar_base64
}

variable "organization_avatar_base64" {
  type        = string
  description = "Base64-encoded PNG or JPEG image."
}
