# By name (it must be unique among the organisation's OAuth configurations)...
data "betterado_serviceendpoint_oauth_configuration" "by_name" {
  name = "Example GitHub Enterprise OAuth app"
}

# ...or by ID.
data "betterado_serviceendpoint_oauth_configuration" "by_id" {
  id = "00000000-0000-0000-0000-000000000001"
}

output "oauth_configuration_client_id" {
  value = data.betterado_serviceendpoint_oauth_configuration.by_name.client_id
}
