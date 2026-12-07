data "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_group" "reviewers" {
  scope        = data.betterado_project.example.id
  display_name = "Environment reviewers"
}

resource "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "staging"
}

# Permissions on one environment. Leave out environment_id to set them on every
# environment of the project.
resource "betterado_environment_permissions" "example" {
  project_id     = data.betterado_project.example.id
  environment_id = betterado_environment.example.id
  principal      = betterado_group.reviewers.descriptor

  permissions = {
    View          = "allow"
    Use           = "allow"
    ManageHistory = "deny"
  }
}
