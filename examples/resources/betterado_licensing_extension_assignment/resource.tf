# Give one organization user a seat of an installed Marketplace extension.
# The seat is billed by the Marketplace when the extension is paid.
variable "user_id" {
  type        = string
  description = "The id of the organization user (their account entitlement id)."
}

resource "betterado_licensing_extension_assignment" "example" {
  extension_id = "ms.feed" # "<publisher>.<extension>" of an installed extension
  user_id      = var.user_id
}
