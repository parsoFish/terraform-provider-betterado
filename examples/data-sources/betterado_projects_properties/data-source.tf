data "betterado_project" "example" {
  name = "my-project"
}

# Read the properties of several projects in one call; `keys` is optional and
# supports the wildcards `?` and `*`.
data "betterado_projects_properties" "example" {
  project_ids = [data.betterado_project.example.project_id]
  keys        = ["System.CurrentProcessTemplateId"]
}

output "process_template_id" {
  value = data.betterado_projects_properties.example.projects[data.betterado_project.example.project_id].properties["System.CurrentProcessTemplateId"]
}
