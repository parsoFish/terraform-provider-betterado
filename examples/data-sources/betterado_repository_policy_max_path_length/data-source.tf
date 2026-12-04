data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_max_path_length" "example" {
  project_id      = data.betterado_project.example.id
  repository_ids  = [data.betterado_git_repository.example.id]
  max_path_length = 260
}

data "betterado_repository_policy_max_path_length" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_repository_policy_max_path_length.example.id
}

output "max_path_length_revision" {
  value = data.betterado_repository_policy_max_path_length.example.revision
}
