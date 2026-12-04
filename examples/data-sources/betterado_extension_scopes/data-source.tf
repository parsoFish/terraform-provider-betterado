# Preview the scopes a specific extension version requests before installing it.
data "betterado_extension_scopes" "by_name" {
  publisher_name = "ms-devlabs"
  extension_name = "workitem-feature-timeline"
  version        = "1.0.0"
}

# Or select the extension by its id.
data "betterado_extension_scopes" "by_id" {
  extension_id = "workitem-feature-timeline"
}

output "requested_scopes" {
  value = [for s in data.betterado_extension_scopes.by_name.scopes : s.value]
}
