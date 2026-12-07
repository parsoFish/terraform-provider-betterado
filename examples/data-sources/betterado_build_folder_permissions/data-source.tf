data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do in one build folder: the permissions set on the
# folder itself, the ones it inherits, and the effective result.
data "betterado_build_folder_permissions" "example" {
  project_id = data.betterado_project.example.id
  path       = "\\Nightly"
  principal  = data.betterado_group.readers.descriptor
}

output "can_view_builds" {
  value = data.betterado_build_folder_permissions.example.effective_permissions["ViewBuilds"] == "allow"
}
