data "betterado_test_variables" "example" {
  project_id = var.project_id
}

output "test_variable_names" {
  value = [for v in data.betterado_test_variables.example.variables : v.name]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
