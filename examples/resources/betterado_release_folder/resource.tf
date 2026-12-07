data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_release_folder" "example" {
  project_id  = data.betterado_project.example.id
  path        = "\\MyFolder"
  description = "Folder for MyFolder release pipelines"

  # Azure DevOps deletes every release definition in a folder together with the
  # folder. By default destroy refuses while any exist; set this to true to
  # delete them as well.
  force_destroy = false
}

output "folder_created_by" {
  value = betterado_release_folder.example.created_by
}
