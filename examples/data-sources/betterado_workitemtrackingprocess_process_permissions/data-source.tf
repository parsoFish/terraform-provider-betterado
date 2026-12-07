data "betterado_workitemtrackingprocess_process" "example" {
  id = "00000000-0000-0000-0000-000000000000" # process ID (UUID)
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
