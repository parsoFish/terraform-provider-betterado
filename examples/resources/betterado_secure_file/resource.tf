data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_secure_file" "signing_certificate" {
  project_id = data.betterado_project.example.id
  name       = "signing-certificate.pfx"

  # The content is kept as sensitive state; changing it
  # uploads the file again as a new secure file.
  content_base64 = var.signing_certificate_base64

  # Let every pipeline of the project use the file.
  allow_access = true

  properties = {
    thumbprint = "0123456789ABCDEF0123456789ABCDEF01234567"
  }
}

variable "signing_certificate_base64" {
  type        = string
  description = "Base64-encoded content of the signing certificate."
  sensitive   = true
}
