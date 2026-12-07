data "betterado_project" "example" {
  name = "ExampleProject"
}

# Every repository of the project that was deleted and can still be restored.
data "betterado_git_deleted_repositories" "example" {
  project_id       = data.betterado_project.example.id
  recycle_bin_only = true
}

output "deleted_repositories" {
  value = [for r in data.betterado_git_deleted_repositories.example.repositories : "${r.name} deleted by ${r.deleted_by.display_name}"]
}
