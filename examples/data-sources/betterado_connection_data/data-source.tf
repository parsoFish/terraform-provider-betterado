# Read the connection data of the organization, including the access mappings
# of the location service.
data "betterado_connection_data" "example" {
  connect_options = "IncludeServices"
}

output "deployment_type" {
  value = data.betterado_connection_data.example.deployment_type
}

output "access_point_monikers" {
  value = [for m in data.betterado_connection_data.example.location_service_data.access_mappings : m.moniker]
}
