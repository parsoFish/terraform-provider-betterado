data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do on one iteration: the permissions set on that
# iteration, the ones it inherits and the effective result. Leave `path` out to
# read the project's root iteration.
data "betterado_iteration_permissions" "example" {
  project_id = data.betterado_project.example.id
  path       = "Sprint 1"
  principal  = data.betterado_group.readers.descriptor
}

output "readers_can_read_sprint_1" {
  value = data.betterado_iteration_permissions.example.effective_permissions["GENERIC_READ"] == "allow"
}
