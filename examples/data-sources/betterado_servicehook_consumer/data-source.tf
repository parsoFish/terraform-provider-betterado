# One consumer: its credentials inputs and its actions.
data "betterado_servicehook_consumer" "bamboo" {
  consumer_id = "bamboo"
}

output "bamboo_inputs" {
  value = [for i in data.betterado_servicehook_consumer.bamboo.input_descriptors : i.id]
}

output "bamboo_secret_inputs" {
  value = [
    for i in data.betterado_servicehook_consumer.bamboo.input_descriptors : i.id
    if i.is_confidential
  ]
}
