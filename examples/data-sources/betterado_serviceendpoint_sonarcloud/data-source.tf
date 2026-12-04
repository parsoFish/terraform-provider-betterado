data "betterado_project" "example" {
  name = "Example Project"
}

# By service endpoint name...
data "betterado_serviceendpoint_sonarcloud" "by_name" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "Example SonarCloud"
}

# ...or by service endpoint ID.
data "betterado_serviceendpoint_sonarcloud" "by_id" {
  project_id          = data.betterado_project.example.id
  service_endpoint_id = "00000000-0000-0000-0000-000000000001"
}

output "sonarcloud_url" {
  value = data.betterado_serviceendpoint_sonarcloud.by_name.url
}
