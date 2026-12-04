data "betterado_notification_subscription_diagnostics" "example" {
  subscription_id = betterado_notification_subscription.example.id
}

output "delivery_tracing_enabled" {
  value = data.betterado_notification_subscription_diagnostics.example.delivery_tracing_enabled
}
