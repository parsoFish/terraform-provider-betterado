data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_policy_configuration_revision" "example" {
  project_id       = data.betterado_project.example.id
  configuration_id = 42
  revision         = 1
}

output "revision_was_blocking" {
  value = data.betterado_policy_configuration_revision.example.blocking
}
