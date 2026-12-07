# Look up a service principal by display name.
data "betterado_service_principal" "build_service" {
  display_name = "Project Collection Build Service (myorg)"
}

# Or by descriptor.
data "betterado_service_principal" "by_descriptor" {
  descriptor = "aadsp.OTk5OTk5OTktMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAx"
}

output "build_service_descriptor" {
  value = data.betterado_service_principal.build_service.descriptor
}

output "application_id" {
  value = data.betterado_service_principal.by_descriptor.application_id
}
