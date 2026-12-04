data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_workitem_type_states" "example" {
  project_id     = data.betterado_project.example.id
  work_item_type = "Bug"
}

output "bug_states" {
  value = { for state in data.betterado_workitem_type_states.example.states : state.name => state.category }
}
