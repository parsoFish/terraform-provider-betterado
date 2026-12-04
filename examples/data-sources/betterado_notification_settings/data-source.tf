# The organisation-wide notification settings.
data "betterado_notification_settings" "example" {}

output "default_group_delivery_preference" {
  value = data.betterado_notification_settings.example.default_group_delivery_preference
}
