data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_policy_configuration" "example" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "policy_type" {
  value = data.betterado_policy_configuration.example.type_display_name
}

output "policy_settings" {
  value = jsondecode(data.betterado_policy_configuration.example.settings)
}
