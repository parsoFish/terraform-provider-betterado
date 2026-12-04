data "betterado_workitemtrackingprocess_workitemtype_behavior" "example" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.UserStory"
  behavior_ref_name = "System.RequirementBacklogBehavior"
}

output "is_default" {
  value = data.betterado_workitemtrackingprocess_workitemtype_behavior.example.is_default
}
