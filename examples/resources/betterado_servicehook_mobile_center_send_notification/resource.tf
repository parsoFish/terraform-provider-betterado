data "betterado_project" "example" {
  name = "ExampleProject"
}

# Send a notification to Visual Studio App Center when a work item is updated.
resource "betterado_servicehook_mobile_center_send_notification" "example" {
  publisher_id = "tfs"
  event_type   = "workitem.updated"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  url                    = "https://appcenter.ms/hooks/example"
  business_justification = "Keep the App Center backlog in step with Azure DevOps."
}
