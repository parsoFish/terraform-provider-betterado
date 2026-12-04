data "betterado_project" "example" {
  name = "ExampleProject"
}

# Whether Advanced Security is switched on for repositories created in the
# project from now on. Turning either on bills per active committer and needs an
# Azure subscription linked to the organisation.
resource "betterado_advanced_security_project_enablement" "example" {
  project_id                         = data.betterado_project.example.id
  enable_secret_protection_on_create = true
  enable_code_security_on_create     = false
}
