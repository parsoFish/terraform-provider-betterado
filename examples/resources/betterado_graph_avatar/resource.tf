data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "Contributors"
}

# Replaces the avatar of the group. Destroying the resource deletes the
# uploaded image; Azure DevOps then serves the generated default again.
resource "betterado_graph_avatar" "example" {
  subject_descriptor = data.betterado_group.contributors.descriptor
  image              = var.avatar_base64
}

variable "avatar_base64" {
  type        = string
  description = "Base64-encoded PNG or JPEG image."
}
