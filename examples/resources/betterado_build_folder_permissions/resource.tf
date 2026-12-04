resource "betterado_project" "example" {
  name               = "Example Project"
  description        = "Managed by Terraform"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_group" "example" {
  project_id = betterado_project.example.id
  name       = "[Example Project]\\Readers"
}

resource "betterado_build_folder_permissions" "example" {
  project_id = betterado_project.example.id
  path       = "\\"
  principal  = data.betterado_group.example.descriptor
  replace    = false

  permissions = {
    ViewBuilds          = "allow"
    EditBuildDefinition = "deny"
    DeleteBuilds        = "deny"
    QueueBuilds         = "allow"
  }
}
