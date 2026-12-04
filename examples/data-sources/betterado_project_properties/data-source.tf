data "betterado_project" "example" {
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
