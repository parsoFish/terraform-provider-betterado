data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# The files and folders directly under the root of the default branch.
data "betterado_git_repository_items" "root" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
}

# Everything under /docs on a branch.
data "betterado_git_repository_items" "docs" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  scope_path      = "/docs"
  recursion_level = "full"
  version_type    = "branch"
  version         = "main"
}

# The metadata of a fixed set of paths, in one request.
data "betterado_git_repository_items" "selected" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  paths           = ["/README.md", "/docs/index.md"]
  recursion_level = "none"
}

output "root_paths" {
  value = [for i in data.betterado_git_repository_items.root.items : i.path]
}
