# A document in the data store of an extension that is already installed.
resource "betterado_extension_data_document" "example" {
  publisher_name  = "ms-devlabs"
  extension_name  = "custom-terraform-tasks"
  collection_name = "example-settings"
  document_id     = "defaults"

  content = jsonencode({
    region  = "westeurope"
    retries = 3
  })
}
