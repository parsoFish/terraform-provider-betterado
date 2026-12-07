data "betterado_project" "example" {
  name = "ExampleProject"
}

# Trigger a build on a MyGet feed when code is pushed.
resource "betterado_servicehook_myget_trigger_build" "example" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  feed_id                = "example-feed"
  build_source_id        = "00000000-0000-0000-0000-000000000000"
  business_justification = "Build on every push."
}
