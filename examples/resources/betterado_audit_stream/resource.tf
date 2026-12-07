variable "splunk_token" {
  type      = string
  sensitive = true
}

# Streams the organisation's audit log to a Splunk HTTP Event Collector.
# Audit streaming needs an organisation connected to Microsoft Entra ID.
resource "betterado_audit_stream" "splunk" {
  consumer_type = "Splunk"
  display_name  = "Audit log to Splunk"
  status        = "enabled"

  consumer_inputs = {
    SplunkUrl                 = "https://splunk.example.com:8088"
    SplunkEventCollectorToken = var.splunk_token
  }

  # Replay the last 7 days of audit events when the stream is created.
  days_to_backfill = 7
}
