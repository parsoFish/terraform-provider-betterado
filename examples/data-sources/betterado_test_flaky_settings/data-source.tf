data "betterado_test_flaky_settings" "example" {
  project_id = var.project_id
}

output "flaky_detection_type" {
  value = data.betterado_test_flaky_settings.example.flaky_detection_type
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
