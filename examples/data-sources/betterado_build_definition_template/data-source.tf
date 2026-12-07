data "betterado_project" "example" {
  name = "ExampleProject"
}

# A template by its ID (built-in IDs include "blank" and "vsBuild")...
data "betterado_build_definition_template" "blank" {
  project_id = data.betterado_project.example.id
  id         = "blank"
}

# ...or by its name.
data "betterado_build_definition_template" "dotnet" {
  project_id = data.betterado_project.example.id
  name       = ".NET Desktop"
}

output "dotnet_template_body" {
  value = data.betterado_build_definition_template.dotnet.template
}
