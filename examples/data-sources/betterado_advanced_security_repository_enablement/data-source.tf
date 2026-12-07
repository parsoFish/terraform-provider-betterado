data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-repo"
}

data "betterado_advanced_security_repository_enablement" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
}

output "secret_protection_enabled" {
  value = data.betterado_advanced_security_repository_enablement.example.secret_protection_enabled
}
