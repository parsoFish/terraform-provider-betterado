data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

# The object ID of the root folder is the one item whose path is "/".
data "betterado_git_repository_items" "root" {
  project_id      = data.betterado_project.example.id
  repository_id   = data.betterado_git_repository.example.id
  scope_path      = "/"
  recursion_level = "none"
}

data "betterado_git_repository_tree" "root" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  object_id     = [for i in data.betterado_git_repository_items.root.items : i.object_id if i.path == "/"][0]
  recursive     = true
}

output "tree_paths" {
  value = [for e in data.betterado_git_repository_tree.root.tree_entries : e.relative_path]
}
