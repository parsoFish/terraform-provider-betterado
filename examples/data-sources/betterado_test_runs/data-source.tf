data "betterado_project" "example" {
  name = "ExampleProject"
}

# Every test run of the project.
data "betterado_test_runs" "all" {
  project_id = data.betterado_project.example.id
}

# The ten runs of one build that were published by automation.
data "betterado_test_runs" "build" {
  project_id = data.betterado_project.example.id
  build_uri  = "vstfs:///Build/Build/42"
  automated  = true
  top        = 10
}

output "run_names" {
  value = [for r in data.betterado_test_runs.build.runs : "${r.name} (${r.state})"]
}
