data "betterado_project" "example" {
  name = "ExampleProject"
}

# Send every run-state change of one pipeline to a storage queue, with a
# trimmed payload. Exactly one event block is required.
resource "betterado_servicehook_storage_queue_pipelines" "example" {
  project_id   = data.betterado_project.example.id
  account_name = "myexamplestorageaccount"
  account_key  = var.storage_account_key
  queue_name   = "my-pipeline-events"

  ttl          = 3600
  visi_timeout = 30

  status                    = "enabled"
  resource_details_to_send  = "minimal"
  messages_to_send          = "text"
  detailed_messages_to_send = "none"
  business_justification    = "Feeds the release dashboard"

  run_state_changed_event {
    pipeline_id       = "42"
    run_state_filter  = "Completed"
    run_result_filter = "Failed"
  }
}

variable "storage_account_key" {
  type      = string
  sensitive = true
}

# The other event blocks are job_state_changed_event, stage_state_changed_event,
# approval_pending_event, approval_completed_event and check_updated_event.
