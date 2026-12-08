data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_serviceendpoint_generic" "example" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "example-endpoint"
  server_url            = "https://example.com/"
  username              = "example"
  password              = "example-password"
}

# A task check that runs the Query work items gate. A task definition that has its own resource
# (Invoke Azure Function, Invoke REST API, ...) is refused: use that resource instead.
resource "betterado_check_task" "example" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = betterado_serviceendpoint_generic.example.id
  target_resource_type = "endpoint"
  display_name         = "Gate"

  definition_id      = "f1e4b0e6-017e-4819-8a48-ef19ae96e289"
  definition_name    = "queryWorkItems"
  definition_version = "0.280.0"

  inputs = {
    queryId      = "11111111-2222-4333-8444-555555555555"
    maxThreshold = "0"
    minThreshold = "0"
  }
}
