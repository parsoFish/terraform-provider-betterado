data "betterado_project" "example" {
  name = "ExampleProject"
}

# Publish the packages of a completed build to a MyGet feed.
resource "betterado_servicehook_myget_publish_package" "example" {
  publisher_id = "tfs"
  event_type   = "build.complete"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  feed_id                = "example-feed"
  package_source_id      = "00000000-0000-0000-0000-000000000000"
  business_justification = "Publish release builds."
}
