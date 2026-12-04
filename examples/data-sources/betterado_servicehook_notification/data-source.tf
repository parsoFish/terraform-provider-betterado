# One delivery record of a subscription: its status, result and what was sent.
data "betterado_servicehook_notification" "example" {
  subscription_id = "00000000-0000-0000-0000-000000000000"
  notification_id = 1
}

output "notification_result" {
  value = data.betterado_servicehook_notification.example.result
}
