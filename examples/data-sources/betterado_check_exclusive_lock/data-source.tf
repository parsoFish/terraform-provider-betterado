data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_environment" "example" {
  name       = "ExampleEnvironment"
  project_id = data.betterado_project.example.id
}

# Look a check up by its id ...
data "betterado_check_exclusive_lock" "by_id" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

# ... or by the resource it is configured on.
data "betterado_check_exclusive_lock" "by_target" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = data.betterado_environment.example.id
  target_resource_type = "environment"
}

output "lock_behavior" {
  value = data.betterado_check_exclusive_lock.by_target.lock_behavior
}
