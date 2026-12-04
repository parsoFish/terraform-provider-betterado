data "betterado_workitemtrackingprocess_system_controls" "example" {
  process_id        = "00000000-0000-0000-0000-000000000000" # ID of an inherited process
  work_item_type_id = "Custom.MyWorkItemType"
}

output "edited_system_controls" {
  value = [for control in data.betterado_workitemtrackingprocess_system_controls.example.controls : control.id]
}
