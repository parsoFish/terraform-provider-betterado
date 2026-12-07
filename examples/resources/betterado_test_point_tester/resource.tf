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
