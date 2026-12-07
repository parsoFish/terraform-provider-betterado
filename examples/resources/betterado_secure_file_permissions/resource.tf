variable "secure_file_id" {
  description = "The ID of an existing secure file of the project."
  type        = string
}

data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_group" "release_managers" {
  scope        = data.betterado_project.example.id
  display_name = "Release managers"
}

resource "betterado_secure_file_permissions" "example" {
  project_id     = data.betterado_project.example.id
  secure_file_id = var.secure_file_id
  principal      = betterado_group.release_managers.descriptor

  permissions = {
    View = "allow"
    Use  = "allow"
  }
}
