data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do with service hooks in a project: the permissions
# set on the project's token, the ones it inherits, and the effective result.
data "betterado_servicehook_permissions" "example" {
  project_id = data.betterado_project.example.id
  principal  = data.betterado_group.readers.descriptor
}

output "can_publish_events" {
  value = data.betterado_servicehook_permissions.example.effective_permissions["PublishEvents"] == "allow"
}
