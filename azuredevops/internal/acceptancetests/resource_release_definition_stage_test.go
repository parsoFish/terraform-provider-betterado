//go:build (all || resource_release_definition) && !exclude_resource_release_definition

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionStageParityDelayTaskID is the built-in Delay task: it runs on the server, without an agent.
const releaseDefinitionStageParityDelayTaskID = "28782b92-5e8e-4458-9751-a71cd1492bae"

// releaseDefinitionStageParityIdentities returns the ids of two identities of the fixture project, to own a stage in turn.
func releaseDefinitionStageParityIdentities(t *testing.T, projectID string) (string, string) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	groups, err := clients.IdentityClient.ListGroups(context.Background(), identity.ListGroupsArgs{ScopeIds: &projectID})
	if err != nil {
		t.Fatalf("listing the groups of the project: %v", err)
	}
	ids := []string{}
	for _, g := range *groups {
		if g.Id != nil {
			ids = append(ids, g.Id.String())
		}
	}
	sort.Strings(ids)
	if len(ids) < 2 {
		t.Fatalf("the project has %d groups, the test needs two identities", len(ids))
	}
	return ids[0], ids[1]
}

// releaseDefinitionStageParityOptions are the values of the stage of the stage tests.
type releaseDefinitionStageParityOptions struct {
	owner          string
	conditionType  string
	emailType      string
	triggerType    string
	phaseType      string
	taskID         string
	parallelType   string
	executionOrder string
	queueDepth     int
	approvalMins   int
	bindings       string
	delayMinutes   string
}

func releaseDefinitionStageParityDefaults(owner string) releaseDefinitionStageParityOptions {
	return releaseDefinitionStageParityOptions{
		owner:          owner,
		conditionType:  "event",
		emailType:      "Always",
		triggerType:    "rollbackRedeploy",
		phaseType:      "runOnServer",
		taskID:         releaseDefinitionStageParityDelayTaskID,
		executionOrder: "afterSuccessfulGates",
		queueDepth:     1,
		approvalMins:   525600,
		bindings:       releaseDefinitionStageParityBindingHCL("ListRegions", "west"),
		delayMinutes:   "0",
	}
}

// releaseDefinitionStageParityBindingHCL is one data source binding with every attribute set.
func releaseDefinitionStageParityBindingHCL(name, region string) string {
	return fmt.Sprintf(`
        {
          data_source_name           = %[1]q
          endpoint_id                = "0b2b4c0e-7e7d-4a0c-9d57-6a38b0a7a001"
          endpoint_url               = "https://example.invalid/%[2]s/regions"
          callback_context_template  = "{\"skip\":\"{{skip}}\"}"
          callback_required_template = "true"
          initial_context_template   = "{\"top\":\"10\"}"
          headers = {
            "X-Region" = %[2]q
            "X-Trace"  = "enabled"
          }
          parameters = {
            region = %[2]q
            top    = "10"
          }
        }`, name, region)
}

// releaseDefinitionStageParityHCL is the stages block of the stage tests: one stage, deployable without an agent or an approver.
func releaseDefinitionStageParityHCL(o releaseDefinitionStageParityOptions) string {
	parallel := ""
	if o.parallelType != "" {
		parallel = fmt.Sprintf(`
        deployment_input = [{
          parallel_execution = [{
            type = %q
          }]
        }]`, o.parallelType)
	}
	return fmt.Sprintf(`
  stages = [{
    name  = "Production"
    rank  = 1
    owner = %[1]q

    condition = [{
      condition_type = %[2]q
      name           = "ReleaseStarted"
    }]

    environment_options = [{
      email_notification_type = %[3]q
    }]

    execution_policy = [{
      concurrency_count = 2
      queue_depth_count = %[4]d
    }]

    environment_trigger = [{
      trigger_type = %[5]q
    }]

    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = %[6]q
%[12]s
      workflow_task = [{
        task_id      = %[7]q
        display_name = "Delay"
        version_spec = "1.*"
        inputs       = { delayForMinutes = %[11]q }
      }]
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
      approval_options = [{
        execution_order    = %[8]q
        timeout_in_minutes = %[9]d
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    process_parameters = [{
      input = [{
        name           = "region"
        default_value  = "west"
        parameter_type = "string"
      }]
      data_source_binding = [%[10]s
      ]
    }]
  }]
  force_delete = true
`, o.owner, o.conditionType, o.emailType, o.queueDepth, o.triggerType, o.phaseType, o.taskID, o.executionOrder, o.approvalMins, o.bindings, o.delayMinutes, parallel)
}

// releaseDefinitionStageParityCheckLive asserts what the service holds for the stage of the state.
func releaseDefinitionStageParityCheckLive(owner string, queueDepth int, bindingNames ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := releaseDefinitionExtLiveDefinition(s)
		if err != nil {
			return err
		}
		if def.Environments == nil || len(*def.Environments) != 1 {
			return fmt.Errorf("expected one stage on the service, got %v", def.Environments)
		}
		env := (*def.Environments)[0]
		if env.Owner == nil || converter.ToString(env.Owner.Id, "") != owner {
			return fmt.Errorf("service holds owner %v, want %s", env.Owner, owner)
		}
		if env.ExecutionPolicy == nil || converter.ToInt(env.ExecutionPolicy.QueueDepthCount, -1) != queueDepth {
			return fmt.Errorf("service holds execution policy %v, want queue depth %d", env.ExecutionPolicy, queueDepth)
		}
		if env.DeployStep == nil || env.DeployStep.Id == nil {
			return fmt.Errorf("service holds no deploy step for the stage")
		}
		if env.ProcessParameters == nil || env.ProcessParameters.DataSourceBindings == nil {
			return fmt.Errorf("service holds no data source bindings")
		}
		bindings := *env.ProcessParameters.DataSourceBindings
		if len(bindings) != len(bindingNames) {
			return fmt.Errorf("service holds %d data source bindings, want %d", len(bindings), len(bindingNames))
		}
		for i, want := range bindingNames {
			if got := converter.ToString(bindings[i].DataSourceName, ""); got != want {
				return fmt.Errorf("service holds data source binding %d %q, want %q", i, got, want)
			}
			if bindings[i].Headers == nil || len(*bindings[i].Headers) != 2 {
				return fmt.Errorf("service holds headers %v on binding %d, want two", bindings[i].Headers, i)
			}
			if bindings[i].Parameters == nil || len(*bindings[i].Parameters) != 2 {
				return fmt.Errorf("service holds parameters %v on binding %d, want two", bindings[i].Parameters, i)
			}
		}
		return nil
	}
}

// TestAccReleaseDefinition_stageExtras covers the stage attributes added by the stage parity work: the owner, the
// validators of the stage enumerations and bounded numbers, the computed references (deploy step, current release,
// condition result, definition of an environment trigger) and the data source bindings of the process parameters:
// set non-default values, read them back, change them, import.
func TestAccReleaseDefinition_stageExtras(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	ownerA, ownerB := releaseDefinitionStageParityIdentities(t, fixture.ProjectID)
	config := func(o releaseDefinitionStageParityOptions) string {
		return releaseDefinitionExtConfig(name, fixture, "", "", releaseDefinitionStageParityHCL(o))
	}
	invalid := func(change func(o *releaseDefinitionStageParityOptions), message string) resource.TestStep {
		o := releaseDefinitionStageParityDefaults(ownerA)
		change(&o)
		return resource.TestStep{Config: config(o), PlanOnly: true, ExpectError: regexp.MustCompile(message)}
	}

	first := releaseDefinitionStageParityDefaults(ownerA)
	second := releaseDefinitionStageParityDefaults(ownerB)
	second.queueDepth = 0
	second.executionOrder = "beforeGates"
	second.approvalMins = 1440
	second.bindings = releaseDefinitionStageParityBindingHCL("ListRegions", "east") + "," + releaseDefinitionStageParityBindingHCL("ListZones", "north")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			// Values the service rejects, or silently replaces, are rejected at plan time.
			invalid(func(o *releaseDefinitionStageParityOptions) { o.conditionType = "when" }, `(?s)condition_type.*must\s+be\s+one\s+of`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.phaseType = "agentless" }, `(?s)phase_type.*must\s+be\s+one\s+of`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.parallelType = "noPar" }, `(?s)parallel_execution.*type.*must\s+be\s+one\s+of`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.taskID = "CmdLine@2" }, `(?s)"CmdLine@2"\s+given\s+for\s+"[^"]*task_id"\s+is\s+not\s+a\s+UUID`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.emailType = "Sometimes" }, `(?s)email_notification_type.*must\s+be\s+one\s+of`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.triggerType = "rollback" }, `(?s)trigger_type.*must\s+be\s+one\s+of`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.queueDepth = 2 }, `(?s)queue_depth_count.*must\s+be\s+one\s+of`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.executionOrder = "inSequence" }, `(?s)execution_order.*must\s+be\s+one\s+of`),
			invalid(func(o *releaseDefinitionStageParityOptions) { o.approvalMins = 525601 }, `(?s)timeout_in_minutes.*must\s+be\s+between`),
			{
				Config: config(first),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.owner", ownerA),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.condition.0.condition_type", "event"),
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, "stages.0.condition.0.result"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.environment_options.0.email_notification_type", "Always"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.execution_policy.0.queue_depth_count", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.pre_deploy_approval.0.approval_options.0.execution_order", "afterSuccessfulGates"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.pre_deploy_approval.0.approval_options.0.timeout_in_minutes", "525600"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.deploy_phase.0.phase_type", "runOnServer"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.deploy_phase.0.workflow_task.0.task_id", releaseDefinitionStageParityDelayTaskID),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "stages.0.deploy_step_id"),
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, "stages.0.current_release_id"),
					resource.TestCheckResourceAttrPair(releaseDefinitionExtNode, "stages.0.environment_trigger.0.release_definition_id", releaseDefinitionExtNode, "id"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.input.0.name", "region"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.data_source_name", "ListRegions"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.endpoint_id", "0b2b4c0e-7e7d-4a0c-9d57-6a38b0a7a001"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.endpoint_url", "https://example.invalid/west/regions"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.callback_context_template", `{"skip":"{{skip}}"}`),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.callback_required_template", "true"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.initial_context_template", `{"top":"10"}`),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.headers.%", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.headers.X-Region", "west"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.parameters.%", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.parameters.region", "west"),
					releaseDefinitionStageParityCheckLive(ownerA, 1, "ListRegions"),
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						live := strconv.Itoa(converter.ToInt((*def.Environments)[0].DeployStep.Id, 0))
						return resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.deploy_step_id", live)(s)
					},
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config(first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            releaseDefinitionExtNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_delete"},
			},
			{
				Config: config(second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.owner", ownerB),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.execution_policy.0.queue_depth_count", "0"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.pre_deploy_approval.0.approval_options.0.execution_order", "beforeGates"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.pre_deploy_approval.0.approval_options.0.timeout_in_minutes", "1440"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.#", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.endpoint_url", "https://example.invalid/east/regions"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.0.parameters.region", "east"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.1.data_source_name", "ListZones"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.data_source_binding.1.headers.X-Region", "north"),
					resource.TestCheckResourceAttrPair(releaseDefinitionExtNode, "stages.0.environment_trigger.0.release_definition_id", releaseDefinitionExtNode, "id"),
					releaseDefinitionStageParityCheckLive(ownerB, 0, "ListRegions", "ListZones"),
					// The service assigns a new deploy step with some saves (it did on this one), so the id is not carried over from the state.
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						live := strconv.Itoa(converter.ToInt((*def.Environments)[0].DeployStep.Id, 0))
						return resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.deploy_step_id", live)(s)
					},
				),
			},
			{Config: config(second), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// releaseDefinitionStageParityCreateRelease starts a release of the definition and waits until the service reports it as the
// current release of the stage. The release deploys by itself: the stage has an automated approval and a server task.
func releaseDefinitionStageParityCreateRelease(t *testing.T, projectID string, definitionID *int) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	created, err := clients.ReleaseClient.CreateRelease(context.Background(), release.CreateReleaseArgs{
		Project: &projectID,
		ReleaseStartMetadata: &release.ReleaseStartMetadata{
			DefinitionId: definitionID,
			Description:  converter.String("created by the stage acceptance test"),
		},
	})
	if err != nil {
		t.Fatalf("creating a release of definition %d: %v", *definitionID, err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		def, err := clients.ReleaseClient.GetReleaseDefinition(context.Background(), release.GetReleaseDefinitionArgs{Project: &projectID, DefinitionId: definitionID})
		if err != nil {
			t.Fatalf("reading definition %d: %v", *definitionID, err)
		}
		if def.Environments != nil && len(*def.Environments) == 1 && (*def.Environments)[0].CurrentRelease != nil &&
			converter.ToInt((*def.Environments)[0].CurrentRelease.Id, 0) == *created.Id {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("release %d was not reported as the current release of the stage within two minutes", *created.Id)
		}
		time.Sleep(3 * time.Second)
	}
}

// TestAccReleaseDefinition_stageCurrentRelease covers the computed current_release_id of a stage: null until a release is
// deployed to the stage, the id of that release after.
func TestAccReleaseDefinition_stageCurrentRelease(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	owner, _ := releaseDefinitionStageParityIdentities(t, fixture.ProjectID)
	config := releaseDefinitionExtConfig(name, fixture, "", "", releaseDefinitionStageParityHCL(releaseDefinitionStageParityDefaults(owner)))

	var definitionID int
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, "stages.0.current_release_id"),
					func(s *terraform.State) error {
						id, err := strconv.Atoi(s.RootModule().Resources[releaseDefinitionExtNode].Primary.ID)
						definitionID = id
						return err
					},
				),
			},
			{
				PreConfig: func() { releaseDefinitionStageParityCreateRelease(t, fixture.ProjectID, &definitionID) },
				Config:    config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "stages.0.current_release_id"),
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						live := strconv.Itoa(converter.ToInt((*def.Environments)[0].CurrentRelease.Id, 0))
						return resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.current_release_id", live)(s)
					},
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
