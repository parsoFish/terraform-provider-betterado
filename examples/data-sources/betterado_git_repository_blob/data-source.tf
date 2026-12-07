data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"
}

data "betterado_git_repository_blob" "example" {
  project_id    = data.betterado_project.example.id
  repository_id = data.betterado_git_repository.example.id
  sha1          = "a94a8fe5ccb19ba61c4c0873d391e987982fbbd3"
}

output "blob_size" {
  value = data.betterado_git_repository_blob.example.size
}
