data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepository"
}

data "betterado_pipeline_recommended_templates" "example" {
  project_id      = data.betterado_project.example.id
  repository_type = "TfsGit"
  repository_id   = data.betterado_git_repository.example.id
  branch          = "main"
}

output "recommended_template_names" {
  value = [for t in data.betterado_pipeline_recommended_templates.example.templates : t.name]
}
