# Every service hooks consumer, with how it authenticates and the inputs it takes.
data "betterado_servicehook_consumers" "all" {}

# Only the consumers that can receive events of one publisher.
data "betterado_servicehook_consumers" "for_tfs" {
  publisher_id = "tfs"
}

output "external_consumers" {
  value = [
    for c in data.betterado_servicehook_consumers.all.consumers : c.id
    if c.authentication_type == "external"
  ]
}
