data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do with one service endpoint: the permissions set on
# the endpoint itself, the ones it inherits and the effective result. Leave out
# serviceendpoint_id to read the project-wide token.
data "betterado_serviceendpoint_permissions" "example" {
  project_id         = data.betterado_project.example.id
  serviceendpoint_id = "00000000-0000-0000-0000-000000000001"
  principal          = data.betterado_group.readers.descriptor
}

output "can_use_endpoint" {
  value = data.betterado_serviceendpoint_permissions.example.effective_permissions["Use"] == "allow"
}
