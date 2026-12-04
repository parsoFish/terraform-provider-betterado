# Every notification event type the organisation offers.
data "betterado_notification_event_types" "all" {}

# Only the event types of one publisher.
data "betterado_notification_event_types" "build" {
  publisher_id = "ms.vss-build.build-event-publisher"
}

output "build_event_type_ids" {
  value = [for e in data.betterado_notification_event_types.build.event_types : e.id]
}
