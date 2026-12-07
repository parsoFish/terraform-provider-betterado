data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_check_task" "example" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "check_definition" {
  value = data.betterado_check_task.example.definition_name
}
