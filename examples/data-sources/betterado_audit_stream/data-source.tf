data "betterado_audit_stream" "example" {
  stream_id = 1
}

output "audit_stream_status" {
  value = data.betterado_audit_stream.example.status
}
