resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "Example inherited process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc"
}

resource "betterado_workitemtrackingprocess_workitemtype" "example" {
  name       = "Example Work Item"
  process_id = betterado_workitemtrackingprocess_process.example.id
}

# Show the work item type on the Stories backlog and make it the default type
# for new items added there.
resource "betterado_workitemtrackingprocess_workitemtype_behavior" "example" {
  process_id        = betterado_workitemtrackingprocess_process.example.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.example.reference_name
  behavior_ref_name = "System.RequirementBacklogBehavior"
  is_default        = true
}
