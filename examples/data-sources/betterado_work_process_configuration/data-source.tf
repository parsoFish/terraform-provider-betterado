data "betterado_project" "example" {
  name = "ExampleProject"
}

# The backlog categories and well-known fields of the project's process.
data "betterado_work_process_configuration" "example" {
  project_id = data.betterado_project.example.id
}

output "requirement_backlog_name" {
  value = data.betterado_work_process_configuration.example.requirement_backlog.name
}

output "effort_field" {
  value = data.betterado_work_process_configuration.example.type_fields["Effort"].reference_name
}
