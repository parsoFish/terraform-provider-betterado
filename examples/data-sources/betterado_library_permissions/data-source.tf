data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do in the project's library: the permissions set on
# the library itself, the ones it inherits, and the effective result.
data "betterado_library_permissions" "example" {
  project_id = data.betterado_project.example.id
  principal  = data.betterado_group.readers.descriptor
}

output "can_use_library_items" {
  value = data.betterado_library_permissions.example.effective_permissions["Use"] == "allow"
}
