data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_folder" "example" {
  project_id = data.betterado_project.example.id
  path       = "\\MyFolder"
}

output "build_folder_created_by" {
  value = data.betterado_build_folder.example.created_by.display_name
}
