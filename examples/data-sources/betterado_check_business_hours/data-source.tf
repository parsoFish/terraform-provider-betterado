data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_environment" "example" {
  name       = "ExampleEnvironment"
  project_id = data.betterado_project.example.id
}

# Find the business hours check attached to a resource ...
data "betterado_check_business_hours" "by_target" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = data.betterado_environment.example.id
  target_resource_type = "environment"
}

# ... or read it by its id.
data "betterado_check_business_hours" "by_id" {
  project_id = data.betterado_project.example.id
  id         = data.betterado_check_business_hours.by_target.id
}
