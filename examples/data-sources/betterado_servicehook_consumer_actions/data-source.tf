# The actions of the Azure Service Bus consumer.
data "betterado_servicehook_consumer_actions" "service_bus" {
  consumer_id = "azureServiceBus"
}

output "service_bus_actions" {
  value = [for a in data.betterado_servicehook_consumer_actions.service_bus.actions : a.id]
}
