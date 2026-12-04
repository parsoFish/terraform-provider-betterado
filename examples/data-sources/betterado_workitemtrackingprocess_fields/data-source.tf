data "betterado_workitemtrackingprocess_fields" "example" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
}

output "required_fields" {
  value = [for field in data.betterado_workitemtrackingprocess_fields.example.fields : field.reference_name if field.required == true]
}
