# Look up the id of a system state by name ...
data "betterado_workitemtrackingprocess_state" "new" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
  name              = "New"
}

# ... or read one by id.
data "betterado_workitemtrackingprocess_state" "by_id" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
  id                = data.betterado_workitemtrackingprocess_state.new.id
}

output "new_state_category" {
  value = data.betterado_workitemtrackingprocess_state.by_id.state_category
}
