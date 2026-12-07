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
