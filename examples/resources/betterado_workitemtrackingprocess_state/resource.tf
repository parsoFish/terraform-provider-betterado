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

resource "betterado_workitemtrackingprocess_state" "example" {
  process_id        = betterado_workitemtrackingprocess_process.example.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.example.reference_name
  name              = "In Review"
  color             = "#007ACC"
  state_category    = "InProgress"
}
