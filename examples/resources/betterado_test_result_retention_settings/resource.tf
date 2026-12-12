# Takes over the project's test result retention. Destroying the resource puts back
# the settings the project had before.
resource "betterado_test_result_retention_settings" "example" {
  project_id                           = var.project_id
  automated_results_retention_duration = 60
  manual_results_retention_duration    = 400
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
