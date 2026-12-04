# Every extension request in the organisation.
data "betterado_extension_requests" "all" {}

# Only the requests for one extension.
data "betterado_extension_requests" "one" {
  publisher_name = "ms-devlabs"
  extension_name = "custom-terraform-tasks"
}

output "requested_extension_names" {
  value = [for r in data.betterado_extension_requests.all.requested_extensions : r.extension_name]
}
