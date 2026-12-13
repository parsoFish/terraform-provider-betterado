data "betterado_client_config" "current" {}

output "organization_url" {
  value = data.betterado_client_config.current.organization_url
}
