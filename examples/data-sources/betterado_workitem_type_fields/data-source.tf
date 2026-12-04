data "betterado_project" "example" {
  name = "my-project"
}

# Every field of the work item type with its rules.
data "betterado_workitem_type_fields" "example" {
  project_id     = data.betterado_project.example.id
  work_item_type = "Bug"
}

# Just one field.
data "betterado_workitem_type_fields" "state" {
  project_id           = data.betterado_project.example.id
  work_item_type       = "Bug"
  field_reference_name = "System.State"
}

output "required_bug_fields" {
  value = [for field in data.betterado_workitem_type_fields.example.fields : field.reference_name if field.always_required]
}

output "bug_state_values" {
  value = data.betterado_workitem_type_fields.state.fields[0].allowed_values
}
