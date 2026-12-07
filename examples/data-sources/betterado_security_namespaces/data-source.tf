# List all available security namespaces
data "betterado_security_namespaces" "all" {}

output "namespace_count" {
  value = length(data.betterado_security_namespaces.all.namespaces)
}

output "namespace_names" {
  value = [for ns in data.betterado_security_namespaces.all.namespaces : ns.name]
}

# Only the namespaces local to the organization, with their metadata and actions
data "betterado_security_namespaces" "local" {
  local_only = true
}

output "local_namespace_actions" {
  value = {
    for ns in data.betterado_security_namespaces.local.namespaces : ns.name => [for a in ns.actions : a.name]
  }
}
