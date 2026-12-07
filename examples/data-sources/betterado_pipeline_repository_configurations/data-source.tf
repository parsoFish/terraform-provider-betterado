data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepository"
}

data "betterado_pipeline_repository_configurations" "example" {
  project_id      = data.betterado_project.example.id
  repository_type = "TfsGit"
  repository_id   = data.betterado_git_repository.example.id
  branch          = "main"
}

output "pipeline_configuration_paths" {
  value = [for c in data.betterado_pipeline_repository_configurations.example.configurations : c.path]
}
