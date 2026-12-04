data "betterado_workitemtrackingprocess_process_fields" "example" {
  process_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

output "identity_fields" {
  value = [for f in data.betterado_workitemtrackingprocess_process_fields.example.fields : f.reference_name if f.is_identity]
}
