resource "betterado_test_plan" "example" {
  project_id = var.project_id
  name       = "Sprint 1 Test Plan"
}

resource "betterado_test_configuration" "chrome" {
  project_id = var.project_id
  name       = "Chrome"
  values     = { "Browser" = "Chrome" }
}

# A static suite with default configurations and testers.
resource "betterado_test_suite" "example" {
  project_id      = var.project_id
  plan_id         = betterado_test_plan.example.id
  parent_suite_id = betterado_test_plan.example.root_suite_id
  name            = "API Tests"
  suite_type      = "staticTestSuite"

  inherit_default_configurations = false
  default_configuration_ids      = [betterado_test_configuration.chrome.id]
  default_testers                = [var.tester_identity_id]
}

# A dynamic suite is filled by a work item query.
resource "betterado_test_suite" "dynamic" {
  project_id      = var.project_id
  plan_id         = betterado_test_plan.example.id
  parent_suite_id = betterado_test_plan.example.root_suite_id
  name            = "Open bugs"
  suite_type      = "dynamicTestSuite"
  query_string    = "SELECT [System.Id] FROM WorkItems WHERE [System.WorkItemType] = 'Bug' AND [System.State] = 'Active'"
}

# A requirement suite holds the tests of one requirement work item.
resource "betterado_test_suite" "requirement" {
  project_id      = var.project_id
  plan_id         = betterado_test_plan.example.id
  parent_suite_id = betterado_test_plan.example.root_suite_id
  name            = "Login requirement"
  suite_type      = "requirementTestSuite"
  requirement_id  = var.requirement_work_item_id
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}

variable "tester_identity_id" {
  type        = string
  description = "Identity id of the tester."
}

variable "requirement_work_item_id" {
  type        = number
  description = "Id of the requirement work item."
}
