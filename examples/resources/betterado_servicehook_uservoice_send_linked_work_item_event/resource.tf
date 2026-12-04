variable "uservoice_auth_token" {
  type      = string
  sensitive = true
}

data "betterado_project" "example" {
  name = "ExampleProject"
}

# Send an event to UserVoice when a work item is created or updated.
# The action supports workitem.created and workitem.updated.
resource "betterado_servicehook_uservoice_send_linked_work_item_event" "example" {
  publisher_id = "tfs"
  event_type   = "workitem.created"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }

  url                    = "https://example.uservoice.com/api/v1/azure_devops/events"
  auth_token             = var.uservoice_auth_token
  business_justification = "Keep UserVoice suggestions in step with linked work items"
}
