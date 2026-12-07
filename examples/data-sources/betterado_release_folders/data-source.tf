data "betterado_project" "example" {
  name = "MyProject"
}

# Every release folder of the project, ordered by path.
data "betterado_release_folders" "all" {
  project_id  = data.betterado_project.example.id
  query_order = "ascending"
}

# The folders at and below one path.
data "betterado_release_folders" "team" {
  project_id = data.betterado_project.example.id
  path       = "\\Team"
}

output "folder_paths" {
  value = [for folder in data.betterado_release_folders.all.folders : folder.path]
}
