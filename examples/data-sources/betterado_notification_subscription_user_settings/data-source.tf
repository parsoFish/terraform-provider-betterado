# Whether the authenticated identity is opted out of a shared subscription.
data "betterado_notification_subscription_user_settings" "example" {
  subscription_id = "ms.vss-build.build-requested-personal-subscription"
}

output "opted_out" {
  value = data.betterado_notification_subscription_user_settings.example.opted_out
}
