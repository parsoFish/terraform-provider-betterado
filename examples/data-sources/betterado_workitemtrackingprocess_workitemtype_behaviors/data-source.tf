data "betterado_workitemtrackingprocess_workitemtype_behaviors" "example" {
  process_id        = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.UserStory"
}

output "behavior_ids" {
  value = [for behavior in data.betterado_workitemtrackingprocess_workitemtype_behaviors.example.behaviors : behavior.behavior_id]
}
