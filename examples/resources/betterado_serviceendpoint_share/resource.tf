data "betterado_project" "home" {
  name = "Example Project"
}

resource "betterado_project" "other" {
  name = "Other Project"
}

resource "betterado_serviceendpoint_generic" "example" {
  project_id            = data.betterado_project.home.id
  service_endpoint_name = "Example Generic Connection"
  server_url            = "https://some-server.example.com"
}

# Share the connection into another project. name and description default to
# those of the connection in its own project; every attribute forces a new share.
resource "betterado_serviceendpoint_share" "example" {
  service_endpoint_id = betterado_serviceendpoint_generic.example.id
  project_id          = data.betterado_project.home.id
  shared_project_id   = betterado_project.other.id
}
