data "betterado_workitemtrackingprocess_process_field" "example" {
  process_id     = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
  reference_name = "System.Title"
}

output "field_type" {
  value = data.betterado_workitemtrackingprocess_process_field.example.type
}
