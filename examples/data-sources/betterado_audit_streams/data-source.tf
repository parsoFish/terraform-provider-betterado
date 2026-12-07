data "betterado_audit_streams" "all" {}

output "audit_stream_status" {
  value = { for s in data.betterado_audit_streams.all.streams : s.display_name => s.status }
}
