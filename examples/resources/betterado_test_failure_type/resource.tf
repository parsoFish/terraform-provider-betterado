data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_test_failure_type" "flaky_network" {
  project_id = data.betterado_project.example.id
  name       = "Flaky network"
}
