data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_repository_limited_ref_criteria" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
}

output "visible_namespaces" {
  value = data.betterado_git_repository_limited_ref_criteria.example.ref_namespaces
}
