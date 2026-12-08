data "betterado_test_result_retention_settings" "example" {
  project_id = var.project_id
}

output "automated_results_retention_days" {
  value = data.betterado_test_result_retention_settings.example.automated_results_retention_duration
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
