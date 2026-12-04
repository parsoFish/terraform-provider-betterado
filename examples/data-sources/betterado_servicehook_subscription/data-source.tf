data "betterado_servicehook_subscription" "example" {
  id = "00000000-0000-0000-0000-000000000000"
}

output "subscription_event_type" {
  value = data.betterado_servicehook_subscription.example.event_type
}
