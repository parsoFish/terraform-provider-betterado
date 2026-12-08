resource "betterado_test_variable" "example" {
  project_id     = var.project_id
  name           = "Browser"
  description    = "The browser to run tests against"
  allowed_values = ["Chrome", "Firefox", "Edge"]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
