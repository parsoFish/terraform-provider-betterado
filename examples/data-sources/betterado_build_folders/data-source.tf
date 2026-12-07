data "betterado_project" "example" {
  name = "MyProject"
}

# The folder "\MyFolder" and every folder below it.
data "betterado_build_folders" "example" {
  project_id  = data.betterado_project.example.id
  path        = "\\MyFolder"
  query_order = "folderAscending"
}

output "folder_paths" {
  value = [for f in data.betterado_build_folders.example.folders : f.path]
}
