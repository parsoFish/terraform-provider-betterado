# Every publisher, with its event types and the inputs of both.
data "betterado_servicehook_publishers" "all" {}

# Only the publishers a subscription for one project can use.
data "betterado_servicehook_publishers" "tfs" {
  publisher_ids = ["tfs"]
}

output "tfs_event_types" {
  value = [for e in data.betterado_servicehook_publishers.tfs.publishers[0].supported_events : e.id]
}
