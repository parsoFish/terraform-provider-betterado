data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_git_templates" "gitignore" {
  project_id = data.betterado_project.example.id
  type       = "gitignore"
}

output "gitignore_templates" {
  value = [for t in data.betterado_git_templates.gitignore.templates : t.name]
}
