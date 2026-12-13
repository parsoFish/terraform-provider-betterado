resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Fabrikam Process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

resource "betterado_workitemtrackingprocess_workitemtype" "example" {
  process_id  = betterado_workitemtrackingprocess_process.example.id
  name        = "My Work Item Type"
  color       = "#CC293D"
  description = "A custom work item type"
  icon        = "icon_airplane"
}
