data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  name       = "ExampleRepo"
  project_id = data.betterado_project.example.id
}

resource "betterado_repository_policy_reserved_names" "example" {
  project_id     = data.betterado_project.example.id
  repository_ids = [data.betterado_git_repository.example.id]
}

data "betterado_repository_policy_reserved_names" "example" {
  project_id = data.betterado_project.example.id
  id         = betterado_repository_policy_reserved_names.example.id
}

output "reserved_names_revision" {
  value = data.betterado_repository_policy_reserved_names.example.revision
}
