data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do with one query folder: the permissions set on the
# folder itself, the ones it inherits and the effective result. Leave `path` out to
# read the project's query root.
data "betterado_workitemquery_permissions" "example" {
  project_id = data.betterado_project.example.id
  path       = "Team/Reports"
  principal  = data.betterado_group.readers.descriptor
}

output "readers_can_contribute" {
  value = data.betterado_workitemquery_permissions.example.effective_permissions["Contribute"] == "allow"
}
