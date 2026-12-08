resource "betterado_test_plan" "example" {
  project_id  = var.project_id
  name        = "Sprint 1 Test Plan"
  description = "Regression coverage for sprint 1"
  area_path   = "MyProject\\TeamA"
  start_date  = "2031-02-01T00:00:00Z"
  end_date    = "2031-03-01T00:00:00Z"

  sync_outcome_across_suites = true

  # Optional links to the build and release the plan tests.
  build_definition_id               = var.build_definition_id
  release_definition_id             = var.release_definition_id
  release_environment_definition_id = var.release_environment_definition_id
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}

variable "build_definition_id" {
  type        = number
  description = "Id of the build definition the plan tests."
}

variable "release_definition_id" {
  type        = number
  description = "Id of the release definition the plan tests."
}

variable "release_environment_definition_id" {
  type        = number
  description = "Id of the release stage the plan tests."
}
