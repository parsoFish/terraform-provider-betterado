data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_repository_branches" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
}

output "branches_behind_the_default" {
  value = [for b in data.betterado_git_repository_branches.example.branches : b.name if b.behind_count > 0]
}
