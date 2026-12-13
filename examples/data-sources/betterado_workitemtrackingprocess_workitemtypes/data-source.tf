resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Fabrikam Process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

data "betterado_workitemtrackingprocess_workitemtypes" "behaviors" {
  process_id = betterado_workitemtrackingprocess_process.example.id
}

# Every work item type with its backlog behaviors, states and form layout.
output "default_behaviors" {
  value = {
    for wit in data.betterado_workitemtrackingprocess_workitemtypes.behaviors.work_item_types :
    wit.reference_name => [for b in wit.behaviors : b.behavior_id if b.is_default]
  }
}
