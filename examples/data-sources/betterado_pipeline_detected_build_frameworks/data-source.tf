data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepository"
}

data "betterado_pipeline_detected_build_frameworks" "example" {
  project_id      = data.betterado_project.example.id
  repository_type = "TfsGit"
  repository_id   = data.betterado_git_repository.example.id
  branch          = "main"
}

output "detected_framework_ids" {
  value = [for f in data.betterado_pipeline_detected_build_frameworks.example.frameworks : f.id]
}
