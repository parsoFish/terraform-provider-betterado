data "betterado_project" "example" {
  name = "ExampleProject"
}

# Send a notification to a Zapier Zap whenever a work item is updated.
resource "betterado_servicehook_zapier_send_notification" "example" {
  publisher_id = "tfs"
  event_type   = "workitem.updated"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  url = "https://hooks.zapier.com/hooks/standard/000000/example/"
}
