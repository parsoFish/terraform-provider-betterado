data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_release_settings" "example" {
  project_id = data.betterado_project.example.id

  retention = {
    days_to_keep_deleted_releases = 30
    default_environment_retention_policy = {
      days_to_keep     = 20
      releases_to_keep = 5
      retain_build     = false
    }
    maximum_environment_retention_policy = {
      days_to_keep     = 200
      releases_to_keep = 15
      retain_build     = true
    }
  }

  compliance = {
    check_for_credentials_and_other_secrets = true
  }
}
