resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Fabrikam Process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

resource "betterado_workitemtrackingprocess_workitemtype" "example" {
  process_id = betterado_workitemtrackingprocess_process.example.id
  name       = "Fabrikam Work Item"
  color      = "#CC293D"
  icon       = "icon_airplane"
}

data "betterado_workitemtrackingprocess_field" "example" {
  process_id        = betterado_workitemtrackingprocess_process.example.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.example.reference_name
  field_id          = "System.Title"
}

output "title_required" {
  value = data.betterado_workitemtrackingprocess_field.example.required
}
