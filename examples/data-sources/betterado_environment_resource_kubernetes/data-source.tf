data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-environment"
}

# Look the resource up by name within its environment ...
data "betterado_environment_resource_kubernetes" "by_name" {
  project_id     = data.betterado_project.example.id
  environment_id = data.betterado_environment.example.environment_id
  name           = "my-k8s-resource"
}

# ... or by id.
data "betterado_environment_resource_kubernetes" "by_id" {
  project_id     = data.betterado_project.example.id
  environment_id = data.betterado_environment.example.environment_id
  resource_id    = 7
}
