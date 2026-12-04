data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_servicehook_webhook_tfs" "example" {
  project_id = data.betterado_project.example.id
  url        = "https://example.com/webhook"

  git_push {}
}

# Switch on delivery tracing to troubleshoot why a notification was not delivered.
# delivery_results is reported by the service and cannot be set.
resource "betterado_servicehook_subscription_diagnostics" "example" {
  subscription_id = betterado_servicehook_webhook_tfs.example.id

  delivery_tracing = {
    enabled = true
  }
  evaluation_tracing = {
    enabled = false
  }
}
