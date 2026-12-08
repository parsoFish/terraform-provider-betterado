# Reference the "Operating System" variable every project ships with, by name.
data "betterado_test_variable" "operating_system" {
  project_id = var.project_id
  name       = "Operating System"
}

# Or look one up by id.
data "betterado_test_variable" "by_id" {
  project_id  = var.project_id
  variable_id = "42"
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
