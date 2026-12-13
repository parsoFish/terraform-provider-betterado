resource "betterado_test_plan" "example" {
  project_id = var.project_id
  name       = "Sprint 1 Test Plan"
}

resource "betterado_test_suite" "first" {
  project_id      = var.project_id
  plan_id         = betterado_test_plan.example.id
  parent_suite_id = betterado_test_plan.example.root_suite_id
  name            = "Smoke tests"
  suite_type      = "staticTestSuite"
}

resource "betterado_test_suite" "second" {
  project_id      = var.project_id
  plan_id         = betterado_test_plan.example.id
  parent_suite_id = betterado_test_plan.example.root_suite_id
  name            = "Regression tests"
  suite_type      = "staticTestSuite"
}

# Orders the child suites of the root suite. The list names every entry of the suite:
# a child suite ("suite") or a test case ("testCase").
resource "betterado_test_suite_entry_order" "example" {
  project_id = var.project_id
  suite_id   = betterado_test_plan.example.root_suite_id

  entries = [
    {
      id         = betterado_test_suite.second.id
      entry_type = "suite"
    },
    {
      id         = betterado_test_suite.first.id
      entry_type = "suite"
    },
  ]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
