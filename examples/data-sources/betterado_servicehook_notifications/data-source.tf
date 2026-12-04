# The failed deliveries of a subscription.
data "betterado_servicehook_notifications" "failed" {
  subscription_id = "00000000-0000-0000-0000-000000000000"
  result          = "failed"
  max_results     = 10
}

output "failed_delivery_ids" {
  value = [for n in data.betterado_servicehook_notifications.failed.notifications : n.notification_id]
}
