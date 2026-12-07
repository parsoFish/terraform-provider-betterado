# List all users originating from Azure AD.
data "betterado_users" "aad_users" {
  origin = "aad"
}

output "aad_user_count" {
  value = length(data.betterado_users.aad_users.users)
}

# List the users of one project's scope.
data "betterado_project" "example" {
  name = "example-project"
}

data "betterado_descriptor" "project" {
  storage_key = data.betterado_project.example.id
}

data "betterado_users" "project_users" {
  scope_descriptor = data.betterado_descriptor.project.descriptor
}

output "project_user_domains" {
  value = [for u in data.betterado_users.project_users.users : u.domain]
}
