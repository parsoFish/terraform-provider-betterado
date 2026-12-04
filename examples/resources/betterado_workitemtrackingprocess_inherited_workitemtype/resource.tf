resource "betterado_workitemtrackingprocess_process" "example" {
  name                   = "example-process"
  parent_process_type_id = "adcc42ab-9882-485e-a3ed-7678f01f66bc" # Agile process type ID
}

# Recolour and re-describe the system Bug type of the derived process, and disable it.
resource "betterado_workitemtrackingprocess_inherited_workitemtype" "bug" {
  process_id     = betterado_workitemtrackingprocess_process.example.id
  reference_name = "Microsoft.VSTS.WorkItemTypes.Bug"
  color          = "#c43e1c"
  description    = "Defects found in testing."
  is_enabled     = false
}

# The customized type has a process-specific reference name: use it for the layout resources.
output "bug_reference_name" {
  value = betterado_workitemtrackingprocess_inherited_workitemtype.bug.id
}
