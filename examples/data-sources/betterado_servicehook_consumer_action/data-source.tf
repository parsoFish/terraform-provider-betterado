# One action: the event types it supports and the inputs it takes.
data "betterado_servicehook_consumer_action" "queue_build" {
  consumer_id        = "bamboo"
  consumer_action_id = "queueBuild"
}

output "supported_event_types" {
  value = data.betterado_servicehook_consumer_action.queue_build.supported_event_types
}

output "required_inputs" {
  value = [
    for i in data.betterado_servicehook_consumer_action.queue_build.input_descriptors : i.id
    if i.validation != null && i.validation.is_required
  ]
}
