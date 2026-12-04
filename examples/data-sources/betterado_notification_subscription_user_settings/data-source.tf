# Whether a user is opted out of a shared subscription.
data "betterado_notification_subscription_user_settings" "example" {
  subscription_id = "ms.vss-build.build-requested-personal-subscription"
  user_id         = "00000000-0000-0000-0000-000000000001"
}

output "opted_out" {
  value = data.betterado_notification_subscription_user_settings.example.opted_out
}
