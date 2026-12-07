# List the service principals of the organisation.
data "betterado_service_principals" "all" {}

output "service_principal_names" {
  value = [for sp in data.betterado_service_principals.all.service_principals : sp.display_name]
}
