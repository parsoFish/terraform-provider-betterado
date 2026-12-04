data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_definition" "example" {
  project_id = data.betterado_project.example.id
  name       = "My Pipeline"
}

output "build_definition_id" {
  value = data.betterado_build_definition.example.id
}

# Or look the definition up by its ID.
data "betterado_build_definition" "by_id" {
  project_id    = data.betterado_project.example.id
  definition_id = 42
}

output "build_definition_schedules" {
  value = data.betterado_build_definition.by_id.schedules
}

# The steps of every job of a classic designer pipeline, its build options and process type.
output "build_definition_job_steps" {
  value = [for job in data.betterado_build_definition.by_id.jobs : job.steps]
}

output "build_definition_options" {
  value = data.betterado_build_definition.by_id.option
}

output "build_definition_process_type" {
  value = data.betterado_build_definition.by_id.process_type
}
