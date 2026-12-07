data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_environment" "example" {
  name       = "ExampleEnvironment"
  project_id = data.betterado_project.example.id
}

# Look the check up by the resource it is configured on ...
data "betterado_check_required_template" "by_target" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = data.betterado_environment.example.id
  target_resource_type = "environment"
}

# ... or by its check configuration id.
data "betterado_check_required_template" "by_id" {
  project_id = data.betterado_project.example.id
  id         = data.betterado_check_required_template.by_target.id
}

output "required_templates" {
  value = data.betterado_check_required_template.by_id.required_template
}
