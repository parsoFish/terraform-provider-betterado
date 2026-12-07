data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_environment" "example" {
  name       = "ExampleEnvironment"
  project_id = data.betterado_project.example.id
}

# Look a check up by its id ...
data "betterado_check_rest_api" "by_id" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

# ... or by the resource it is configured on (display_name picks one when there are several).
data "betterado_check_rest_api" "by_target" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = data.betterado_environment.example.id
  target_resource_type = "environment"
  display_name         = "REST API Gate"
}

output "check_method" {
  value = data.betterado_check_rest_api.by_target.method
}
