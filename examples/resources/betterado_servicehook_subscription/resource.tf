data "betterado_project" "example" {
  name = "ExampleProject"
}

# A pipelines event delivered to a webhook (the publisher and consumer ids come
# from the service hooks publishers and consumers APIs).
resource "betterado_servicehook_subscription" "run_completed" {
  publisher_id       = "pipelines"
  event_type         = "ms.vss-pipelines.run-state-changed-event"
  consumer_id        = "webHooks"
  consumer_action_id = "httpRequest"

  publisher_inputs = {
    projectId   = data.betterado_project.example.id
    runStateId  = "Completed"
    runResultId = "Failed"
  }

  consumer_inputs = {
    url                   = "https://example.com/hooks/pipelines"
    resourceDetailsToSend = "minimal"
    basicAuthUsername     = "hook"
  }

  # Secret inputs are never returned by the service; they are kept from this configuration.
  sensitive_consumer_inputs = {
    basicAuthPassword = var.webhook_password
  }
}

# A release event: the provider talks to the release host for the rm publisher.
resource "betterado_servicehook_subscription" "release_created" {
  publisher_id       = "rm"
  event_type         = "ms.vss-release.release-created-event"
  consumer_id        = "slack"
  consumer_action_id = "postMessageToChannel"
  status             = "enabled"

  consumer_inputs = {
    url = var.slack_webhook_url
  }
}

variable "webhook_password" {
  type      = string
  sensitive = true
}

variable "slack_webhook_url" {
  type      = string
  sensitive = true
}
