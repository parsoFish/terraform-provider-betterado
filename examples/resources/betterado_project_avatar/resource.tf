data "betterado_project" "example" {
  name = "ExampleProject"
}

# The image is a base64-encoded PNG or JPEG; filebase64() produces one from a local file.
resource "betterado_project_avatar" "example" {
  project_id = data.betterado_project.example.id
  image      = var.avatar_base64
}

variable "avatar_base64" {
  type        = string
  description = "Base64-encoded PNG or JPEG image."
}
