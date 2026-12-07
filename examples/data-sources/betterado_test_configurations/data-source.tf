data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_test_configurations" "example" {
  project_id = data.betterado_project.example.id
}

output "default_configuration_names" {
  value = [for c in data.betterado_test_configurations.example.configurations : c.name if c.is_default]
}
