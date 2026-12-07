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

# Exactly these pipelines may use the service connection; any other is revoked.
resource "betterado_pipeline_permissions" "example" {
  project_id    = data.betterado_project.example.id
  resource_type = "endpoint"
  resource_id   = betterado_serviceendpoint_generic.example.id
  all_pipelines = false
  pipeline_ids  = [12, 15]
}
