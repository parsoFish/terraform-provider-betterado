data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "example-repo"
  initialization {
    init_type = "Clean"
  }
}

# Secret Protection and Code Security of one repository. Turning either on bills
# per active committer and needs an Azure subscription linked to the organisation.
resource "betterado_advanced_security_repository_enablement" "example" {
  project_id                = data.betterado_project.example.id
  repository_id             = betterado_git_repository.example.id
  secret_protection_enabled = true
  code_security_enabled     = true
  dependabot_enabled        = true
}
