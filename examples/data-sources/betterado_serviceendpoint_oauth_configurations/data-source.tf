# Every OAuth configuration of the organisation...
data "betterado_serviceendpoint_oauth_configurations" "all" {}

# ...or the GitHub ones the caller may use.
data "betterado_serviceendpoint_oauth_configurations" "github" {
  endpoint_type = "github"
  action_filter = "use"
}

output "github_configuration_ids" {
  value = [for c in data.betterado_serviceendpoint_oauth_configurations.github.configurations : c.id]
}
