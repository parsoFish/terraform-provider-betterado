package acceptancetests

import (
	"fmt"
)

// hclReleaseDefinitionWithApprovalOptions creates a release definition with approval_options.
// hclReleaseDefinitionWithApprovalOptions uses the shared fixture project — no inline betterado_project resource.
func hclReleaseDefinitionWithApprovalOptions(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]

      approval_options = [{
        release_creator_can_be_approver                                 = false
        enforce_identity_revalidation                                   = false
        timeout_in_minutes                                              = 1440
        execution_order                                                 = "beforeGates"
        auto_triggered_and_previous_environment_approved_can_be_skipped = false
      }]
    }]

    # ADO requires BOTH pre- and post-deploy approvals to be non-empty on a
    # stage (VS402877).
    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    # ADO REST 7.2 requires a stage-level retention policy (VS402982).
    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]
  }]
}
`, name, fixture.ProjectID)
}

// hclReleaseDefinitionWithEnvironmentOptions creates a release definition with environment_options
// and execution_policy blocks.
// retention_policy and pre_deploy_approval are included to satisfy ADO REST 7.2 (VS402982/VS402877).
// Uses the shared fixture project — no inline betterado_project resource.
func hclReleaseDefinitionWithEnvironmentOptions(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    environment_options = [{
      email_notification_type   = "OnlyOnFailure"
      publish_deployment_status = true
      badge_enabled             = false
      auto_link_work_items      = false
    }]

    execution_policy = [{
      concurrency_count = 1
      queue_depth_count = 0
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

    # ADO requires BOTH pre- and post-deploy approvals to be non-empty on a
    # stage, else create fails with VS402877 ("Pre-approvals or post-approvals
    # … are empty"). The exhaustive _complete test always carried both; the
    # minimal fixtures carried only pre and were never live-run (only _complete
    # was INIT-1's merge gate), so the gap surfaced when every test was finally
    # run with TF_ACC.
    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID)
}

// hclReleaseDefinitionComplete creates an exhaustive release definition that sets a NON-DEFAULT
// value for EVERY option of betterado_release_definition. This is the standing acceptance test
// merge gate as described in WI-8.
//
// Features exercised:
//   - real agent queue (resolved via data source, not 0)
//   - agent_specification set to "ubuntu-22.04" (non-default; AC2/WI-9)
//   - demands on the agent phase
//   - skip_artifacts_download = true, enable_access_token = true
//   - multiConfiguration parallel_execution with multipliers
//   - runOnServer agentless phase with a Delay workflow task
//   - pre/post approvals with full approval_options
//   - pre/post deployment gates with a real ServerGate task (queryWorkItems) referencing the
//     shared fixture's work item query (AC3/WI-9: non-empty queryId)
//   - cd_artifact_trigger + schedule_trigger with NO branch_filter (AC1/WI-9)
//   - non-default retention_policy
//   - non-default environment_options and execution_policy
//   - definition-level + environment-level variables
//   - Build artifact referencing the shared fixture build definition
//   - condition { name = "ReleaseStarted", condition_type = "event" } on first env (required by ADO
//     when a schedule_trigger schedules release creation)
//
// Uses the shared fixture project + build definition — no inline betterado_project resource.
func hclReleaseDefinitionComplete(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
# Resolve the Azure Pipelines hosted queue for the fixture project.
data "betterado_agent_queue" "test" {
  name       = "Azure Pipelines"
  project_id = %[2]q
}

resource "betterado_release_definition" "test" {
  name                = %[1]q
  project_id          = %[2]q
  description         = "Exhaustive acceptance test release definition"
  release_name_format = "Release-$(rev:r)"

  # definition-level variable (non-default)
  variables = {
    MY_VAR = { value = "hello-complete" }
  }

  # Build artifact — the definition_reference ties to the shared fixture build definition.
  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = %[3]q
      project    = %[2]q
    }
  }]

  # cd_artifact_trigger fires on every build of _build; schedule_trigger at 02:00 UTC daily.
  # IMPORTANT: stages 0 must have condition { name = "ReleaseStarted", condition_type = "event" }
  # so that ADO allows the schedule trigger to create releases (ADO rejects otherwise).
  triggers = [{
    cd_artifact_trigger = [{
      artifact_alias = "_build"
      branch_filter = [{
        include = ["refs/heads/main"]
        exclude = []
      }]
    }]

    schedule_trigger = [{
      schedule_only_with_changes = true
      start_hours                = 2
      start_minutes              = 0
      time_zone_id               = "UTC"
      days_to_release            = 62 # Mon–Fri (bits 1+2+4+8+16+32 = 62)
      # Note: branch_filter is not included because ADO does not return branchFilters
      # for schedule triggers in the GET response, which would cause a perpetual diff.
    }]
  }]

  stages = [{
    name = "Staging"
    rank = 1

    # Required by ADO when schedule_trigger is used (schedules release creation event)
    condition = [{
      name           = "ReleaseStarted"
      condition_type = "event"
      value          = ""
    }]

    # stage-level variable (non-default)
    variables = {
      ENV_VAR = { value = "staging-complete" }
    }

    deploy_phase = [{
      name       = "Agent phase"
      rank       = 1
      phase_type = "agentBasedDeployment"

      deployment_input = [{
        queue_id                      = data.betterado_agent_queue.test.id
        agent_specification           = "ubuntu-22.04"
        timeout_in_minutes            = 60
        job_cancel_timeout_in_minutes = 5
        condition                     = "succeeded()"
        skip_artifacts_download       = true
        enable_access_token           = true

        demands = ["Agent.Version -gtVersion 2.0"]

        parallel_execution = [{
          type                 = "multiConfiguration"
          max_number_of_agents = 2
          multipliers          = ["Configuration"]
          continue_on_error    = false
        }]
      }]
      },
      {
        name       = "Agentless phase"
        rank       = 2
        phase_type = "runOnServer"

        deployment_input = [{
          timeout_in_minutes            = 0
          job_cancel_timeout_in_minutes = 1
          condition                     = "succeeded()"
        }]

        workflow_task = [{
          display_name = "Delay"
          task_id      = "28782b92-5e8e-4458-9751-a71cd1492bae"
          version_spec = "1.*"
          enabled      = true
          inputs = {
            delayForMinutes = "1"
          }
        }]
    }]

    # environment options (non-default)
    environment_options = [{
      email_notification_type   = "Always"
      publish_deployment_status = true
      badge_enabled             = false
      auto_link_work_items      = false
    }]

    # execution policy (non-default)
    execution_policy = [{
      concurrency_count = 1
      queue_depth_count = 0
    }]

    # retention policy (non-default)
    retention_policy = [{
      days_to_keep     = 14
      releases_to_keep = 5
      retain_build     = false
    }]

    # pre_deploy_approval with non-default approval_options
    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]

      approval_options = [{
        release_creator_can_be_approver                                 = true
        enforce_identity_revalidation                                   = false
        timeout_in_minutes                                              = 720
        execution_order                                                 = "beforeGates"
        auto_triggered_and_previous_environment_approved_can_be_skipped = false
      }]
    }]

    # post_deploy_approval (non-default: normally automated)
    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    # pre_deployment_gates with a real ServerGate task: queryWorkItems
    pre_deployment_gates = [{
      gates_options = [{
        is_enabled               = true
        timeout                  = 60
        sampling_interval        = 5
        stabilization_time       = 0
        minimum_success_duration = 0
      }]

      gate = [{
        task = [{
          display_name = "Query Work Items"
          task_id      = "f1e4b0e6-017e-4819-8a48-ef19ae96e289"
          version_spec = "0.*"
          enabled      = true
          inputs = {
            queryId = %[4]q
          }
        }]
      }]
    }]

    # post_deployment_gates with the same ServerGate task
    post_deployment_gates = [{
      gates_options = [{
        is_enabled               = true
        timeout                  = 60
        sampling_interval        = 5
        stabilization_time       = 0
        minimum_success_duration = 0
      }]

      gate = [{
        task = [{
          display_name = "Query Work Items"
          task_id      = "f1e4b0e6-017e-4819-8a48-ef19ae96e289"
          version_spec = "0.*"
          enabled      = true
          inputs = {
            queryId = %[4]q
          }
        }]
      }]
    }]
    },
    {
      name = "Production"
      rank = 2

      condition = [{
        name           = "Staging"
        condition_type = "environmentState"
        value          = "4"
      }]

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
`, name, fixture.ProjectID, fmt.Sprintf("%d", fixture.BuildDefinitionID), fixture.WorkItemQueryID)
}
