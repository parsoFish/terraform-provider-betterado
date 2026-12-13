# Reference the default configuration every project ships with, by name.
data "betterado_test_configuration" "windows" {
  project_id = var.project_id
  name       = "Windows 10"
}

# Or look one up by id.
data "betterado_test_configuration" "by_id" {
  project_id       = var.project_id
  configuration_id = "42"
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
