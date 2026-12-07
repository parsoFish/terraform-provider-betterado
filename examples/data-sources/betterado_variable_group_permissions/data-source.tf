data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# What the Readers group may do with one variable group: the permissions set on the
# variable group's token, the ones it inherits, and the effective result.
data "betterado_variable_group_permissions" "example" {
  project_id        = data.betterado_project.example.id
  variable_group_id = "42"
  principal         = data.betterado_group.readers.descriptor
}

output "can_use_variable_group" {
  value = data.betterado_variable_group_permissions.example.effective_permissions["Use"] == "allow"
}
