# Diagnostics (tracing) settings of an existing notification subscription.
resource "betterado_notification_subscription_diagnostics" "example" {
  subscription_id = betterado_notification_subscription.example.id

  delivery_tracing_enabled   = true
  evaluation_tracing_enabled = true
}
