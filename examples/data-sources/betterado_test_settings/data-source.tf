# Every project holds the default "Local Test Run" settings, id 213.
data "betterado_test_settings" "default" {
  project_id       = var.project_id
  test_settings_id = "213"
}

output "default_test_settings_name" {
  value = data.betterado_test_settings.default.name
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
