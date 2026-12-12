# Takes over the project's flaky test settings. Destroying the resource puts back
# the settings the project had before.
resource "betterado_test_flaky_settings" "example" {
  project_id               = var.project_id
  flaky_detection_type     = "system"
  flaky_in_summary_report  = false
  manual_mark_unmark_flaky = true
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
