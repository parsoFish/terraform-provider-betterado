data "betterado_notification_subscription_templates" "example" {}

# The filter and event type of a template, ready to copy into a subscription.
output "build_fails_template" {
  value = one([
    for t in data.betterado_notification_subscription_templates.example.templates : t
    if t.id == "ms.vss-build.build-fails-subscription-template"
  ])
}
