data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_repository_policy_secrets_scanning_alt" "example" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "secrets_scanning_blocking" {
  value = data.betterado_repository_policy_secrets_scanning_alt.example.blocking
}
