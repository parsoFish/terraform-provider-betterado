# One event type of a publisher, with the inputs a subscription can set for it.
data "betterado_servicehook_event_type" "push" {
  publisher_id  = "tfs"
  event_type_id = "git.push"
}

output "push_inputs" {
  value = [for i in data.betterado_servicehook_event_type.push.input_descriptors : i.id]
}
