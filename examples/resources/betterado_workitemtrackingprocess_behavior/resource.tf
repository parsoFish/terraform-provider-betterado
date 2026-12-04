resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Example Agile"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile
}

resource "betterado_workitemtrackingprocess_behavior" "example" {
  process_id                 = betterado_workitemtrackingprocess_process.example.id
  name                       = "Initiatives"
  color                      = "FF8800"
  inherits_behavior_ref_name = "System.PortfolioBacklogBehavior"
}
