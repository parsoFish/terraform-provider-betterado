data "betterado_project" "example" {
  name = "MyProject"
}

resource "betterado_release_folder" "example" {
  project_id = data.betterado_project.example.id
  path       = "\\Payments"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

resource "betterado_release_folder_permissions" "example" {
  project_id = data.betterado_project.example.id
  path       = betterado_release_folder.example.path
  principal  = data.betterado_group.readers.descriptor

  permissions = {
    ViewReleases          = "allow"
    ViewReleaseDefinition = "allow"
    DeleteReleases        = "deny"
  }
}
