data "betterado_project" "example" {
  name = "ExampleProject"
}

# A custom template new classic build definitions can be started from.
resource "betterado_build_definition_template" "example" {
  id          = "example-template"
  project_id  = data.betterado_project.example.id
  name        = "Example template"
  description = "Starts with an empty phase and debug logging on."
  category    = "Custom"
  template = jsonencode({
    variables = {
      "system.debug" = { value = "true", allowOverride = true }
    }
    process = {
      type   = 1
      phases = [{ name = "Phase 1", refName = "Phase_1", jobAuthorizationScope = "projectCollection" }]
    }
    jobAuthorizationScope = "projectCollection"
  })
}
