data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# Every ref of the repository.
data "betterado_git_repository_refs" "all" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
}

# Release tags, with annotated tags resolved to the commit they point to.
data "betterado_git_repository_refs" "release_tags" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  filter        = "tags/v"
  peel_tags     = true
}

output "branch_heads" {
  value = { for r in data.betterado_git_repository_refs.all.refs : r.name => r.object_id if startswith(r.name, "refs/heads/") }
}
