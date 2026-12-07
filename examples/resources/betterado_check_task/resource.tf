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

# A task check that runs the Invoke Azure Function task.
resource "betterado_check_task" "example" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = betterado_serviceendpoint_generic.example.id
  target_resource_type = "endpoint"
  display_name         = "Gate"

  definition_id      = "537fdb7a-a601-4537-aa70-92645a2b5ce4"
  definition_name    = "AzureFunction"
  definition_version = "2.282.0"

  inputs = {
    function          = "https://example.azurewebsites.net/api/gate"
    method            = "POST"
    waitForCompletion = "true"
  }
}
