data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_repository_branch" "example" {
  repository_id = data.betterado_git_repository.example.id
  name          = "main"
}

output "tip_commit" {
  value = data.betterado_git_repository_branch.example.last_commit_id
}

output "locked" {
  value = data.betterado_git_repository_branch.example.is_locked
}
