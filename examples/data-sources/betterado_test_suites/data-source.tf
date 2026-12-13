data "betterado_test_suites" "example" {
  project_id = var.project_id
  plan_id    = "7"
}

output "suite_names" {
  value = [for s in data.betterado_test_suites.example.suites : s.name]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
