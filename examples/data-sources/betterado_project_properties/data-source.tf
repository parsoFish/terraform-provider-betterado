data "betterado_project" "example" {
  name = "my-project"
}

# Read the properties of several projects in one call; `keys` is optional and
# supports the wildcards `?` and `*`.
data "betterado_project_properties" "example" {
  project_ids = [data.betterado_project.example.project_id]
  keys        = ["System.CurrentProcessTemplateId"]
}

output "process_template_id" {
  value = data.betterado_project_properties.example.projects[data.betterado_project.example.project_id].properties["System.CurrentProcessTemplateId"]
  name = "ExampleProject"
}

# Every property of the project, the service's System.* ones included.
data "betterado_project_properties" "all" {
  project_id = data.betterado_project.example.id
}

# Only the properties whose names match (`*` and `?` wildcards).
data "betterado_project_properties" "process" {
  project_id = data.betterado_project.example.id
  keys       = ["System.ProcessTemplate*"]
}

output "process_template_type" {
  value = data.betterado_project_properties.all.properties["System.ProcessTemplateType"]
}
