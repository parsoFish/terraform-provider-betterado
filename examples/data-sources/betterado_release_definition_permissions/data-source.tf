data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# The permissions the Readers group holds on release definition 42.
data "betterado_release_definition_permissions" "example" {
  project_id            = data.betterado_project.example.id
  principal             = data.betterado_group.readers.id
  release_definition_id = 42
}

output "readers_can_view_releases" {
  value = data.betterado_release_definition_permissions.example.effective_permissions["ViewReleases"] == "allow"
}
