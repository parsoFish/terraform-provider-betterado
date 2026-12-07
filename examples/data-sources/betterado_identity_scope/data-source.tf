data "betterado_project" "example" {
  name = "MyProject"
}

# Look a scope up by ID (a team project's scope resolves by the project ID)...
data "betterado_identity_scope" "by_id" {
  id = data.betterado_project.example.id
}

# ...or by name.
data "betterado_identity_scope" "by_name" {
  name = "MyProject"
}

output "project_scope_subject_descriptor" {
  value = data.betterado_identity_scope.by_id.subject_descriptor
}
