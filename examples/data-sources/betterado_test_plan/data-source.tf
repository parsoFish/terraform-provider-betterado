data "betterado_test_plan" "example" {
  project_id = var.project_id
  plan_id    = "42"
}

output "plan_revision" {
  value = data.betterado_test_plan.example.revision
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
