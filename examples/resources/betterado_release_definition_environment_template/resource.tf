data "betterado_project" "example" {
  name = "ExampleProject"
}

# A reusable release stage. The service cannot change a template in place, so
# changing any argument deletes it and creates a new one with a new id.
resource "betterado_release_definition_environment_template" "example" {
  project_id  = data.betterado_project.example.id
  name        = "Deploy web app"
  description = "Agent job with automatic approvals"

  environment = {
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
  }
}
