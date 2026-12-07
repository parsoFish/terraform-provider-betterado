data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# Permissions of one group on the "Shared Queries" root. Leave `path` out for the
# project's query root, or name a folder below Shared Queries ("Team/Reports").
resource "betterado_workitemquery_permissions" "example" {
  project_id = data.betterado_project.example.id
  path       = "/"
  principal  = data.betterado_group.readers.descriptor

  # `replace = true` (the default) clears every permission not named below.
  # With `false` the named ones are merged into the group's existing entry.
  replace = false

  permissions = {
    Read              = "allow"
    Contribute        = "deny"
    Delete            = "deny"
    ManagePermissions = "deny"
  }
}

# Computed from the service: whether the folder inherits permissions, and what
# the group inherits and effectively holds there.
output "readers_can_read" {
  value = betterado_workitemquery_permissions.example.effective_permissions["Read"] == "allow"
}
