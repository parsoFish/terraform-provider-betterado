data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_workitemtracking_field_allowed_values" "bug_state" {
  project_id     = data.betterado_project.example.id
  work_item_type = "Bug"
  field_name     = "System.State"
}

output "bug_states" {
  value = data.betterado_workitemtracking_field_allowed_values.bug_state.allowed_values
}
