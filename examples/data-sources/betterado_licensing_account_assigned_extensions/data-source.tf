# The extensions assigned to users of the organization. Empty when none is.
data "betterado_licensing_account_assigned_extensions" "example" {}

output "assigned_extension_ids" {
  value = [for e in data.betterado_licensing_account_assigned_extensions.example.extensions : e.extension_id]
}
