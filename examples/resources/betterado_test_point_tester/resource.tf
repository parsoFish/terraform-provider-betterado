data "betterado_test_points" "suite" {
  project_id = var.project_id
  plan_id    = var.plan_id
  suite_id   = var.suite_id
}

# Assign a tester to the first test point of the suite. The tester is an identity id.
resource "betterado_test_point_tester" "example" {
  project_id = var.project_id
  plan_id    = var.plan_id
  suite_id   = var.suite_id
  point_id   = data.betterado_test_points.suite.points[0].id
  tester_id  = var.tester_identity_id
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

variable "tester_identity_id" {
  type        = string
  description = "Identity id of the tester."
}
