data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_max_file_size" "example" {
  project_id     = data.betterado_project.example.id
  repository_ids = [data.betterado_git_repository.example.id]
  max_file_size  = 25
}

data "betterado_repository_policy_max_file_size" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_repository_policy_max_file_size.example.id
}

output "max_file_size_revision" {
  value = data.betterado_repository_policy_max_file_size.example.revision
}
