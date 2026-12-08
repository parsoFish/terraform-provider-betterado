resource "betterado_test_configuration" "example" {
  project_id  = var.project_id
  name        = "Chrome on Windows"
  description = "Test configuration for Chrome browser on Windows"
  state       = "active"
  values = {
    "Browser"          = "Chrome"
    "Operating System" = "Windows 10"
  }
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
