data "betterado_project" "example" {
  name = "my-project"
}

# Read an existing work item by id.
data "betterado_workitem" "example" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "work_item_state" {
  value = data.betterado_workitem.example.state
}
