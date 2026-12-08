data "betterado_test_run" "example" {
  project_id = var.project_id
  run_id     = "12345"
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
