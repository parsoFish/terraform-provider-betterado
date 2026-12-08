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

resource "betterado_workitemtrackingprocess_page" "example" {
  process_id        = betterado_workitemtrackingprocess_process.example.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.example.reference_name
  label             = "Fabrikam Page"
}

resource "betterado_workitemtrackingprocess_group" "example" {
  process_id                    = betterado_workitemtrackingprocess_process.example.id
  work_item_type_reference_name = betterado_workitemtrackingprocess_workitemtype.example.reference_name
  page_id                       = betterado_workitemtrackingprocess_page.example.id
  section_id                    = "Section1"
  label                         = "Fabrikam Group"
}

resource "betterado_workitemtrackingprocess_control" "example" {
  process_id                    = betterado_workitemtrackingprocess_process.example.id
  work_item_type_reference_name = betterado_workitemtrackingprocess_workitemtype.example.reference_name
  group_id                      = betterado_workitemtrackingprocess_group.example.id
  control_id                    = "Custom.MyField"
  label                         = "My Field"
}
