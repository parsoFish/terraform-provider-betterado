data "betterado_test_points" "suite" {
  project_id = var.project_id
  plan_id    = var.plan_id
  suite_id   = var.suite_id
}

output "point_testers" {
  value = { for point in data.betterado_test_points.suite.points : point.id => point.tester_display_name }
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}

variable "plan_id" {
  type        = string
  description = "Id of the test plan."
}

variable "suite_id" {
  type        = string
  description = "Id of the test suite."
}
