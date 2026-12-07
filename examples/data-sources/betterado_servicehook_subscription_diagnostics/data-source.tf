data "betterado_servicehook_subscription_diagnostics" "example" {
  subscription_id = "00000000-0000-0000-0000-000000000000"
}

output "delivery_tracing_enabled" {
  value = data.betterado_servicehook_subscription_diagnostics.example.delivery_tracing.enabled
}
