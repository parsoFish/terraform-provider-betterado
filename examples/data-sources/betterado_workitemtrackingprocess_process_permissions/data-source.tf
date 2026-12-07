data "betterado_workitemtrackingprocess_process" "example" {
  name = "Agile"
}

data "betterado_group" "example" {
  name = "[TEAM FOUNDATION]\\Project Collection Administrators"
}

data "betterado_workitemtrackingprocess_process_permissions" "example" {
  process_id = data.betterado_workitemtrackingprocess_process.example.id
  principal  = data.betterado_group.example.descriptor
}

output "effective_permissions" {
  value = data.betterado_workitemtrackingprocess_process_permissions.example.effective_permissions
}
