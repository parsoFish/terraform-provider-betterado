data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

# Rejects pushes that contain credentials or secrets.
resource "betterado_repository_policy_secrets_scanning_alt" "example" {
  project_id     = data.betterado_project.example.id
  enabled        = true
  blocking       = true
  repository_ids = [data.betterado_git_repository.example.id]
}
