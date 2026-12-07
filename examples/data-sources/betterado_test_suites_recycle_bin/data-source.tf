data "betterado_project" "example" {
  name = "ExampleProject"
}

# Every deleted test suite of the project.
data "betterado_test_suites_recycle_bin" "all" {
  project_id = data.betterado_project.example.id
}

# Only the deleted suites of one deleted test plan.
data "betterado_test_suites_recycle_bin" "of_plan" {
  project_id = data.betterado_project.example.id
  plan_id    = 42
}
