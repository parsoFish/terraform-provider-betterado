data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_max_path_length" "example" {
  project_id      = data.betterado_project.example.id
  enabled         = true
  blocking        = true
  repository_ids  = [data.betterado_git_repository.example.id]
  max_path_length = 260

  # Optional: require the Manage Enterprise Policies permission to edit the policy.
  is_enterprise_managed = false
}
