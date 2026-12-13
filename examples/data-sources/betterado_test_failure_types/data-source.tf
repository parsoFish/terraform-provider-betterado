data "betterado_test_failure_types" "project" {
  project_id = var.project_id
}

output "failure_type_names" {
  value = [for failure_type in data.betterado_test_failure_types.project.failure_types : failure_type.name]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
