data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_security_namespace" "project" {
  name = "Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# One group's access control entry on the project token.
data "betterado_security_permission" "readers" {
  namespace_id = data.betterado_security_namespace.project.id
  token        = "$PROJECT:vstfs:///Classification/TeamProject/${data.betterado_project.example.id}"
  principal    = data.betterado_group.readers.descriptor
}

output "readers_can_view" {
  value = data.betterado_security_permission.readers.effective_permissions["GENERIC_READ"]
}
