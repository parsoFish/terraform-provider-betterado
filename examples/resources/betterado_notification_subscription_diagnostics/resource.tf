resource "betterado_notification_subscription" "example" {
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = var.subscriber_id
  channel_type      = "EmailHtml"
}

# Diagnostics (tracing) settings of an existing notification subscription.
resource "betterado_notification_subscription_diagnostics" "example" {
  subscription_id = betterado_notification_subscription.example.id

  delivery_tracing_enabled   = true
  evaluation_tracing_enabled = true
}

variable "subscriber_id" {
  type        = string
  description = "Identity id of the user or group that receives the notifications."
}
