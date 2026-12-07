data "betterado_workitemtrackingprocess_process" "example" {
  id = "00000000-0000-0000-0000-000000000000" # process ID (UUID)
}

data "betterado_group" "example" {
  name = "[TEAM FOUNDATION]\\Project Collection Administrators"
}

resource "betterado_workitemtrackingprocess_process_permissions" "example" {
  process_id = data.betterado_workitemtrackingprocess_process.example.id
  principal  = data.betterado_group.example.descriptor
  replace    = false

  permissions = {
    AdministerProcessPermissions = "allow"
    ReadProcessPermissions       = "allow"
    WriteProcessPermissions      = "deny"
    DeleteProcessPermissions     = "deny"
  }
}
