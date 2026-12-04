# How many deliveries of a subscription succeeded and how many failed.
data "betterado_servicehook_notifications_summary" "example" {
  subscription_ids = ["00000000-0000-0000-0000-000000000000"]
}

output "delivery_counts" {
  value = data.betterado_servicehook_notifications_summary.example.summary
}
