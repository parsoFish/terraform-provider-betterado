resource "betterado_test_plan" "example" {
  project_id = var.project_id
  name       = "Sprint 1 Test Plan"
}

resource "betterado_test_configuration" "chrome" {
  project_id = var.project_id
  name       = "Chrome"
  values     = { "Browser" = "Chrome" }
}

resource "betterado_test_configuration" "firefox" {
  project_id = var.project_id
  name       = "Firefox"
  values     = { "Browser" = "Firefox" }
}

resource "betterado_workitem" "login" {
  project_id = var.project_id
  title      = "A user can sign in"
  type       = "Test Case"
}

# The test case runs in the plan's root suite, once per configuration.
resource "betterado_test_suite_test_case" "login" {
  project_id   = var.project_id
  plan_id      = betterado_test_plan.example.id
  suite_id     = betterado_test_plan.example.root_suite_id
  test_case_id = betterado_workitem.login.id

  point_assignment_configuration_ids = [
    betterado_test_configuration.chrome.id,
    betterado_test_configuration.firefox.id,
  ]
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
