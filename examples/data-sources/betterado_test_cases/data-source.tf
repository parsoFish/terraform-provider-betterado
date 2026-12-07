data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_test_plan" "example" {
  project_id = data.betterado_project.example.id
  name       = "Release plan"
}

data "betterado_test_cases" "example" {
  project_id = data.betterado_project.example.id
  plan_id    = betterado_test_plan.example.id
  suite_id   = betterado_test_plan.example.root_suite_id
}

output "test_case_ids" {
  value = [for tc in data.betterado_test_cases.example.test_cases : tc.work_item_id]
}
