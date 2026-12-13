resource "betterado_notification_subscription" "example" {
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = var.subscriber_id
  channel_type      = "EmailHtml"
}

data "betterado_notification_subscription_diagnostics" "example" {
  subscription_id = betterado_notification_subscription.example.id
}

output "delivery_tracing_enabled" {
  value = data.betterado_notification_subscription_diagnostics.example.delivery_tracing_enabled
}

variable "subscriber_id" {
  type        = string
  description = "Identity id of the user or group that receives the notifications."
}
