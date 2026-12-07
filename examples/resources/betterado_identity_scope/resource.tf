data "betterado_project" "example" {
  name = "MyProject"
}

# A project's scope: its parent is the host scope a generic scope sits under.
data "betterado_identity_scope" "project" {
  id = data.betterado_project.example.id
}

resource "betterado_identity_scope" "example" {
  name                    = "Contoso Services"
  scope_type              = "generic"
  parent_id               = data.betterado_identity_scope.project.parent_id
  admin_group_name        = "Contoso Services Administrators"
  admin_group_description = "Administers the Contoso Services scope"
}
