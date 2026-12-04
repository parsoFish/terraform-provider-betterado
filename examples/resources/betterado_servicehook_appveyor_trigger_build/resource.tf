data "betterado_project" "example" {
  name = "ExampleProject"
}

# Trigger an AppVeyor build on every push to the main branch.
resource "betterado_servicehook_appveyor_trigger_build" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
    branch    = "refs/heads/main"
  }

  webhook_id             = "00000000-0000-0000-0000-000000000000"
  project_name           = "example-project"
  business_justification = "Build on push"
}
