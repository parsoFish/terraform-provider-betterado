data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_release_definition" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExamplePipeline"

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

resource "betterado_release_definition_permissions" "example" {
  project_id            = data.betterado_project.example.id
  principal             = data.betterado_group.readers.id
  release_definition_id = betterado_release_definition.example.id

  # Keyed by the ReleaseManagement2 namespace action names. Values are allow, deny or
  # notset, in any case. With replace = true (the default) every permission the
  # principal holds on the definition and is not listed here is cleared.
  permissions = {
    ViewReleaseDefinition    = "allow"
    EditReleaseDefinition    = "allow"
    DeleteReleaseDefinition  = "deny"
    ManageReleases           = "allow"
    ViewReleases             = "allow"
    CreateReleases           = "allow"
    EditReleaseEnvironment   = "deny"
    DeleteReleaseEnvironment = "deny"
  }
}

# What the principal effectively holds once inheritance is resolved.
output "effective_view_releases" {
  value = betterado_release_definition_permissions.example.effective_permissions["ViewReleases"]
}
