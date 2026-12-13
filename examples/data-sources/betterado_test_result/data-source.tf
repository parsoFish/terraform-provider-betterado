data "betterado_test_result" "example" {
  project_id = var.project_id
  run_id     = "12345"
  result_id  = "100001"
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
