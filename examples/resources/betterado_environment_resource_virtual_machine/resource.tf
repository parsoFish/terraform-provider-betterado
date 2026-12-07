data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-environment"
}

resource "betterado_environment_resource_virtual_machine" "example" {
  project_id     = data.betterado_project.example.id
  environment_id = betterado_environment.example.id
  name           = "example-vm"
  agent_version  = "2.220.0"
  tags           = ["web", "prod"]
}
