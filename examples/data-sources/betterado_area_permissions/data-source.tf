data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do in one area: the permissions set on the area
# itself, the ones it inherits and the effective result. Leave `path` out to read
# the project's root area.
data "betterado_area_permissions" "example" {
  project_id = data.betterado_project.example.id
  path       = "TeamA"
  principal  = data.betterado_group.readers.descriptor
}

output "readers_can_read_team_a" {
  value = data.betterado_area_permissions.example.effective_permissions["GENERIC_READ"] == "allow"
}
