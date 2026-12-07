data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-environment"
}

resource "betterado_variable_group" "example" {
  project_id   = data.betterado_project.example.id
  name         = "example-variable-group"
  allow_access = true

  variable {
    name  = "key"
    value = "value"
  }
}

# The checks configured on several resources, in one call.
data "betterado_check_configurations_query" "example" {
  project_id = data.betterado_project.example.id

  resources = [
    {
      id   = betterado_environment.example.id
      type = "environment"
    },
    {
      id   = betterado_variable_group.example.id
      type = "variablegroup"
    },
  ]
}

output "checks_by_resource" {
  value = [for c in data.betterado_check_configurations_query.example.checks : "${c.target_resource_type}/${c.target_resource_id}: ${c.id}"]
}
