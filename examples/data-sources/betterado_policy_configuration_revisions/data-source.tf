data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_policy_configuration_revisions" "example" {
  project_id       = data.betterado_project.example.id
  configuration_id = 42
}

output "revision_numbers" {
  value = [for r in data.betterado_policy_configuration_revisions.example.revisions : r.revision]
}
