# List the subscriptions of one user or group.
data "betterado_notification_subscriptions" "by_subscriber" {
  target_id   = "00000000-0000-0000-0000-000000000001"
  query_flags = "includeFilterDetails"
}

# List the subscriptions for one event type in one project.
data "betterado_notification_subscriptions" "by_event" {
  condition {
    filter_event_type = "ms.vss-work.workitem-changed-event"
    scope             = "00000000-0000-0000-0000-000000000002"
  }
}

output "subscription_ids" {
  value = data.betterado_notification_subscriptions.by_event.subscriptions[*].id
}
