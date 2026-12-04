data "betterado_project" "example" {
  name = "example-project"
}

# The Task work item type of the project: its fields, states and transitions.
data "betterado_workitem_type" "task" {
  project_id = data.betterado_project.example.id
  name       = "Task"
}

output "task_states" {
  value = [for state in data.betterado_workitem_type.task.states : state.name]
}
