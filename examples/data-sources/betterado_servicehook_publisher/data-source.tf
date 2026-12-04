data "betterado_servicehook_publisher" "tfs" {
  id = "tfs"
}

output "tfs_event_types" {
  value = [for e in data.betterado_servicehook_publisher.tfs.supported_events : e.id]
}
