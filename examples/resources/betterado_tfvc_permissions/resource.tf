resource "betterado_project" "example" {
  name               = "Example Project"
  description        = "Managed by Terraform"
  visibility         = "private"
  version_control    = "Tfvc"
  work_item_template = "Agile"
}

data "betterado_group" "example" {
  project_id = betterado_project.example.id
  name       = "[Example Project]\\Readers"
}

# Permissions on the root of the project's TFVC repository.
resource "betterado_tfvc_permissions" "root" {
  project_id = betterado_project.example.id
  principal  = data.betterado_group.example.descriptor

  permissions = {
    Read       = "allow"
    Checkin    = "deny"
    Merge      = "deny"
    Label      = "allow"
    PendChange = "deny"
  }
}

# Permissions on a folder: path is relative to the project root.
resource "betterado_tfvc_permissions" "folder" {
  project_id = betterado_project.example.id
  path       = "src/app"
  principal  = data.betterado_group.example.descriptor
  replace    = false

  permissions = {
    Checkin = "allow"
  }
}
