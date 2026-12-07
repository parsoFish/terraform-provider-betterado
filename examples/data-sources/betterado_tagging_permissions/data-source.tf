data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

data "betterado_tagging_permissions" "example" {
  project_id = data.betterado_project.example.id
  principal  = data.betterado_group.readers.descriptor
}

output "tagging_effective_permissions" {
  value = data.betterado_tagging_permissions.example.effective_permissions
}
