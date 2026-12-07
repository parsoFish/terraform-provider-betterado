data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

data "betterado_build_definition" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Pipeline"
}

# What the Readers group may do with one pipeline: the permissions set on its
# token, the ones it inherits, and the effective result.
data "betterado_build_definition_permissions" "example" {
  project_id          = data.betterado_project.example.id
  build_definition_id = data.betterado_build_definition.example.id
  principal           = data.betterado_group.readers.descriptor
}

output "can_view_builds" {
  value = data.betterado_build_definition_permissions.example.effective_permissions["ViewBuilds"] == "allow"
}
