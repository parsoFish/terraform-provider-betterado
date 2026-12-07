data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_group" "example" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

resource "betterado_build_definition" "example" {
  project_id      = data.betterado_project.example.id
  name            = "Example Pipeline"
  agent_pool_name = "Azure Pipelines"

  repository {
    repo_type   = "GitHub"
    repo_id     = "example-org/example-repo"
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}

# Permission values are case-insensitive. With `replace = true` (the default) the
# permissions the group holds on this pipeline and `permissions` does not name are
# cleared; with `replace = false` they are kept.
resource "betterado_build_definition_permissions" "example" {
  project_id          = data.betterado_project.example.id
  build_definition_id = betterado_build_definition.example.id
  principal           = data.betterado_group.example.descriptor
  replace             = false

  permissions = {
    ViewBuilds   = "allow"
    QueueBuilds  = "allow"
    DeleteBuilds = "deny"
  }
}

# What the group ends up with, and whether the token inherits from its parent.
output "can_view_builds" {
  value = betterado_build_definition_permissions.example.effective_permissions["ViewBuilds"] == "allow"
}
