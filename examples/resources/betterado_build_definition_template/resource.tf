data "betterado_project" "example" {
  name = "ExampleProject"
}

# A custom template new build definitions can be started from.
resource "betterado_build_definition_template" "example" {
  id          = "example-template"
  project_id  = data.betterado_project.example.id
  name        = "Example template"
  description = "Starts a YAML pipeline with debug logging on."
  category    = "Custom"
  template = jsonencode({
    variables = {
      "system.debug" = { value = "true", allowOverride = true }
    }
    process = {
      type         = 2
      yamlFilename = "azure-pipelines.yml"
    }
    jobAuthorizationScope = "projectCollection"
  })
}
