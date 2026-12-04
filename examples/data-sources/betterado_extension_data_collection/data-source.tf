data "betterado_extension_data_collection" "example" {
  publisher_name  = "ms-devlabs"
  extension_name  = "custom-terraform-tasks"
  collection_name = "example-settings"
}

output "document_ids" {
  value = [for d in data.betterado_extension_data_collection.example.documents : d.document_id]
}
