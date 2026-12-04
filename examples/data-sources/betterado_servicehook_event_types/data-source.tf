# Every event type of a publisher.
data "betterado_servicehook_event_types" "tfs" {
  publisher_id = "tfs"
}

output "tfs_event_type_ids" {
  value = [for e in data.betterado_servicehook_event_types.tfs.event_types : e.id]
}
