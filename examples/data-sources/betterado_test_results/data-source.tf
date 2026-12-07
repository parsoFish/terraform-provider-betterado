data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_test_runs" "latest" {
  project_id = data.betterado_project.example.id
  top        = 1
}

# The failed results of the most recent run.
data "betterado_test_results" "failed" {
  project_id = data.betterado_project.example.id
  run_id     = data.betterado_test_runs.latest.runs[0].id
  outcomes   = ["failed"]
}

output "failed_tests" {
  value = [for r in data.betterado_test_results.failed.results : r.test_case_title]
}
