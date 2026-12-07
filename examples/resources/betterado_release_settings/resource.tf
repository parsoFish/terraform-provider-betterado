data "betterado_project" "example" {
  name = "ExampleProject"
}

# retain_build of the default environment retention policy is the one release
# setting the service lets a project change. The other retention and compliance
# values are reported as read-only attributes.
resource "betterado_release_settings" "example" {
  project_id = data.betterado_project.example.id

  retention = {
    default_environment_retention_policy = {
      retain_build = false
    }
  }
}
