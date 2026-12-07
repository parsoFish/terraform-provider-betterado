data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.example.id
  name       = "Contributors"
}

# What the group holds on the project: set explicitly, inherited, and the effective result.
data "betterado_project_permissions" "contributors" {
  project_id = data.betterado_project.example.id
  principal  = data.betterado_group.contributors.descriptor
}

output "can_delete" {
  value = data.betterado_project_permissions.contributors.effective_permissions["DELETE"]
}
