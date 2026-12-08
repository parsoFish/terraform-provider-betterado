resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Fabrikam Process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

data "betterado_workitemtrackingprocess_behavior" "example" {
  process_id     = betterado_workitemtrackingprocess_process.example.id
  reference_name = "System.RequirementBacklogBehavior"
}

output "stories_backlog_color" {
  value = data.betterado_workitemtrackingprocess_behavior.example.color
}
