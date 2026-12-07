data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "Example Repository"
}

# What the Readers group may do in one repository: the permissions set on the
# repository itself, the ones it inherits, and the effective result.
data "betterado_git_permissions" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  principal     = data.betterado_group.readers.descriptor
}

output "can_create_tags" {
  value = data.betterado_git_permissions.example.effective_permissions["CreateTag"] == "allow"
}
