data "betterado_extension_data_document" "example" {
  publisher_name  = "ms-devlabs"
  extension_name  = "custom-terraform-tasks"
  collection_name = "example-settings"
  document_id     = "defaults"
}

output "region" {
  value = jsondecode(data.betterado_extension_data_document.example.content).region
}
