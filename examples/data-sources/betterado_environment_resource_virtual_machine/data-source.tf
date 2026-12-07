data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-environment"
}

data "betterado_environment_resource_virtual_machine" "example" {
  project_id     = data.betterado_project.example.id
  environment_id = data.betterado_environment.example.id
  name           = "example-vm"
}
