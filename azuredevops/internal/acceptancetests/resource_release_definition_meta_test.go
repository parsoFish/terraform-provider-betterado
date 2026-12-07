//go:build (all || resource_release_definition) && !exclude_resource_release_definition

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionMetaAttrs builds the top-level attributes spliced into the definition of the metadata test.
func releaseDefinitionMetaAttrs(comment string, disabled bool, properties, tags string) string {
	commentLine := ""
	if comment != "" {
		commentLine = fmt.Sprintf("  comment      = %q\n", comment)
	}
	return fmt.Sprintf(`
%[1]s  is_disabled  = %[2]t
  force_delete = true
  properties   = %[3]s
  tags         = %[4]s
`, commentLine, disabled, properties, tags)
}

// releaseDefinitionMetaLiveProperty reads one definition-level property of the live definition, unwrapped.
func releaseDefinitionMetaLiveProperty(def *release.ReleaseDefinition, key string) (string, bool) {
	props, ok := def.Properties.(map[string]interface{})
	if !ok {
		return "", false
	}
	switch v := props[key].(type) {
	case map[string]interface{}:
		value, _ := v["$value"].(string)
		return value, true
	case string:
		return v, true
	}
	return "", false
}

// releaseDefinitionMetaCheckLive asserts what the service holds for the definition of the state.
func releaseDefinitionMetaCheckLive(comment string, disabled bool, properties map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := releaseDefinitionExtLiveDefinition(s)
		if err != nil {
			return err
		}
		if got := converter.ToString(def.Comment, ""); got != comment {
			return fmt.Errorf("service holds comment %q, want %q", got, comment)
		}
		if got := converter.ToBool(def.IsDisabled, false); got != disabled {
			return fmt.Errorf("service holds isDisabled %t, want %t", got, disabled)
		}
		for k, want := range properties {
			if got, ok := releaseDefinitionMetaLiveProperty(def, k); !ok || got != want {
				return fmt.Errorf("service holds property %s = %q (present %t), want %q", k, got, ok, want)
			}
		}
		return nil
	}
}

// releaseDefinitionMetaCheckLiveTags asserts the tags the service holds for the definition of the state, read from the
// tag route (the definition itself does not carry them).
func releaseDefinitionMetaCheckLiveTags(want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[releaseDefinitionExtNode]
		if !ok {
			return fmt.Errorf("%s not in state", releaseDefinitionExtNode)
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		return testutils.EventuallyGone(func() error {
			held, err := clients.ReleaseClient.GetDefinitionTags(context.Background(), release.GetDefinitionTagsArgs{Project: &projectID, DefinitionId: &id})
			if err != nil {
				return err
			}
			got := map[string]bool{}
			for _, tag := range *held {
				got[tag] = true
			}
			if len(got) != len(want) {
				return fmt.Errorf("service holds tags %v, want %v", *held, want)
			}
			for _, tag := range want {
				if !got[tag] {
					return fmt.Errorf("service holds tags %v, want %v", *held, want)
				}
			}
			return nil
		})
	}
}

// TestAccReleaseDefinition_definitionMetadata covers the definition tags (written on their own route and read back from
// it), the per-save comment, the disabled flag, the definition-level
// properties, the force delete option, the computed audit attributes (created by/on, modified by/on, source, soft
// delete flag, last release) and the stage badge url: set non-default values, read them back, change them, import.
func TestAccReleaseDefinition_definitionMetadata(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(comment string, disabled bool, properties, tags string) string {
		return releaseDefinitionExtConfig(name, fixture, "", releaseDefinitionMetaAttrs(comment, disabled, properties, tags), releaseDefinitionExtServerStage())
	}

	var definitionID int
	var firstModifiedOn string
	captureFirst := func(s *terraform.State) error {
		res := s.RootModule().Resources[releaseDefinitionExtNode]
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		definitionID = id
		firstModifiedOn = res.Primary.Attributes["modified_on"]
		return nil
	}
	modifiedMoved := func(s *terraform.State) error {
		if got := s.RootModule().Resources[releaseDefinitionExtNode].Primary.Attributes["modified_on"]; got == firstModifiedOn {
			return fmt.Errorf("modified_on did not move after an update: still %s", got)
		}
		return nil
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			// The service has no project settings status option: true is rejected at plan time.
			{
				Config: releaseDefinitionExtConfig(name, fixture, "", "", `
  stages = [{
    name = "Production"
    rank = 1
    environment_options = [{
      publish_deployment_status_to_devops_project_settings = true
    }]
  }]
`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Unsupported option.*no option to publish deployment status`),
			},
			{
				Config: config("initial save", true, `{ owner = "team-a" }`, `["nightly", "release"]`),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					captureFirst,
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "comment", "initial save"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "is_disabled", "true"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "force_delete", "true"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "properties.%", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "properties.owner", "team-a"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "source", "restApi"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "is_deleted", "false"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "created_by.display_name"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "created_on"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "modified_by.id"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "modified_on"),
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, "last_release_id"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "stages.0.badge_url"),
					releaseDefinitionMetaCheckLive("initial save", true, map[string]string{"owner": "team-a"}),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(releaseDefinitionExtNode, "tags.*", "nightly"),
					resource.TestCheckTypeSetElemAttr(releaseDefinitionExtNode, "tags.*", "release"),
					releaseDefinitionMetaCheckLiveTags("nightly", "release"),
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						badge := ""
						if def.Environments != nil && len(*def.Environments) == 1 {
							badge = converter.ToString((*def.Environments)[0].BadgeUrl, "")
						}
						return resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.badge_url", badge)(s)
					},
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config("initial save", true, `{ owner = "team-a" }`, `["nightly", "release"]`), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config("second save", false, `{ owner = "team-b", cost_centre = "42" }`, `["release", "stable"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "comment", "second save"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "is_disabled", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "properties.%", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "properties.owner", "team-b"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "properties.cost_centre", "42"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "is_deleted", "false"),
					modifiedMoved,
					releaseDefinitionMetaCheckLive("second save", false, map[string]string{"owner": "team-b", "cost_centre": "42"}),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(releaseDefinitionExtNode, "tags.*", "stable"),
					releaseDefinitionMetaCheckLiveTags("release", "stable"),
				),
			},
			{Config: config("second save", false, `{ owner = "team-b", cost_centre = "42" }`, `["release", "stable"]`), PlanOnly: true, ExpectNonEmptyPlan: false},
			// Dropping the comment: the next save records none. Dropping a property from the configuration only stops
			// managing it (the service keeps every property it was given).
			{
				Config: config("", false, `{ owner = "team-b" }`, `["release", "stable"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, "comment"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "properties.%", "1"),
					releaseDefinitionMetaCheckLive("", false, map[string]string{"owner": "team-b", "cost_centre": "42"}),
				),
			},
			{Config: config("", false, `{ owner = "team-b" }`, `["release", "stable"]`), PlanOnly: true, ExpectNonEmptyPlan: false},
			// A release created outside Terraform becomes the last release on the next refresh.
			{
				PreConfig: func() {
					clients, err := testutils.GetDirectClient()
					if err != nil {
						t.Fatalf("building client: %v", err)
					}
					_, err = clients.ReleaseClient.CreateRelease(context.Background(), release.CreateReleaseArgs{
						Project: &fixture.ProjectID,
						ReleaseStartMetadata: &release.ReleaseStartMetadata{
							DefinitionId: &definitionID,
							Description:  converter.String("created by the metadata acceptance test"),
							IsDraft:      converter.Bool(true),
						},
					})
					if err != nil {
						t.Fatalf("creating a release of definition %d: %v", definitionID, err)
					}
				},
				Config: config("", false, `{ owner = "team-b" }`, `["release", "stable"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "last_release_id"),
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						if def.LastRelease == nil || def.LastRelease.Id == nil {
							return fmt.Errorf("the service reports no last release")
						}
						return resource.TestCheckResourceAttr(releaseDefinitionExtNode, "last_release_id", strconv.Itoa(*def.LastRelease.Id))(s)
					},
				),
			},
			{
				ResourceName:      releaseDefinitionExtNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:       true,
				ImportStateVerify: true,
				// force_delete is never read back; an import manages every property the service holds, including cost_centre
				// that the configuration stopped managing.
				ImportStateVerifyIgnore: []string{"force_delete", "properties.%", "properties.cost_centre"},
			},
		},
	})
}

// TestAccReleaseDefinition_deletedOutOfBand: a definition deleted outside Terraform answers 404 on the refresh and
// is planned for creation again instead of failing the run.
func TestAccReleaseDefinition_deletedOutOfBand(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := releaseDefinitionExtConfig(name, fixture, "", "", releaseDefinitionExtServerStage())

	var firstID string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					firstID = s.RootModule().Resources[releaseDefinitionExtNode].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() {
					id, err := strconv.Atoi(firstID)
					if err != nil {
						t.Fatalf("definition id %q: %v", firstID, err)
					}
					clients, err := testutils.GetDirectClient()
					if err != nil {
						t.Fatalf("building client: %v", err)
					}
					err = clients.ReleaseClient.DeleteReleaseDefinition(context.Background(), release.DeleteReleaseDefinitionArgs{
						Project: &fixture.ProjectID, DefinitionId: &id,
					})
					if err != nil {
						t.Fatalf("deleting definition %d outside Terraform: %v", id, err)
					}
				},
				Config: config,
				Check: func(s *terraform.State) error {
					got := s.RootModule().Resources[releaseDefinitionExtNode].Primary.ID
					if got == "" || got == firstID {
						return fmt.Errorf("expected a new definition after the out-of-band delete, id is %q (was %q)", got, firstID)
					}
					return nil
				},
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// releaseDefinitionMetaTaskStage is a stage with an agent phase task and a gate task exercising the task attributes.
func releaseDefinitionMetaTaskStage(fixture SharedFixtureResult, refName, env string, timeout int, continueOnError bool) string {
	return fmt.Sprintf(`
  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"

      deployment_input = [{
        queue_id  = data.betterado_agent_queue.test.id
        condition = "succeeded()"
      }]

      workflow_task = [{
        task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
        display_name = "Command Line"
        version_spec = "2.*"
        ref_name     = %[1]q

        inputs = {
          script = "echo hello"
        }

        environment = {
          STAGE_NAME = %[2]q
        }

        override_inputs = {
          TimeoutInMinutes = "%[3]d"
        }
      }]
    }]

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
          display_name      = "Query Work Items"
          task_id           = "f1e4b0e6-017e-4819-8a48-ef19ae96e289"
          version_spec      = "0.*"
          enabled           = true
          continue_on_error = %[4]t
          ref_name          = "gate-%[1]s"

          inputs = {
            queryId = %[5]q
          }

          environment = {
            GATE_NAME = %[2]q
          }

          override_inputs = {
            TimeoutInMinutes = "%[3]d"
          }
        }]
      }]
    }]
`+releaseDefinitionExtApprovals+`
  }]
`, refName, env, timeout, continueOnError, fixture.WorkItemQueryID)
}

// TestAccReleaseDefinition_taskAttributes covers the reference name, environment variables and override inputs of a
// deploy phase task and of a gate task, and the continue-on-error flag of a gate task: set non-default values,
// read them back, change them, import.
func TestAccReleaseDefinition_taskAttributes(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(refName, env string, timeout int, continueOnError bool) string {
		return fmt.Sprintf(`
data "betterado_agent_queue" "test" {
  name       = "Azure Pipelines"
  project_id = %[1]q
}
%[2]s`, fixture.ProjectID, releaseDefinitionExtConfig(name, fixture, "", "",
			releaseDefinitionMetaTaskStage(fixture, refName, env, timeout, continueOnError)))
	}
	task := "stages.0.deploy_phase.0.workflow_task.0."
	gate := "stages.0.pre_deployment_gates.0.gate.0.task.0."

	live := func(refName, env string, timeout int, continueOnError bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			def, err := releaseDefinitionExtLiveDefinition(s)
			if err != nil {
				return err
			}
			stage := (*def.Environments)[0]
			phase := (*stage.DeployPhases)[0].(map[string]interface{})
			wt := phase["workflowTasks"].([]interface{})[0].(map[string]interface{})
			wantTimeout := strconv.Itoa(timeout)
			if wt["refName"] != refName || wt["environment"].(map[string]interface{})["STAGE_NAME"] != env ||
				wt["overrideInputs"].(map[string]interface{})["TimeoutInMinutes"] != wantTimeout {
				return fmt.Errorf("service holds deploy phase task %v, want refName %s env %s timeout %s", wt, refName, env, wantTimeout)
			}
			gt := (*(*stage.PreDeploymentGates.Gates)[0].Tasks)[0]
			if converter.ToString(gt.RefName, "") != "gate-"+refName || converter.ToBool(gt.ContinueOnError, false) != continueOnError ||
				(*gt.Environment)["GATE_NAME"] != env || (*gt.OverrideInputs)["TimeoutInMinutes"] != wantTimeout {
				return fmt.Errorf("service holds gate task %+v, want refName gate-%s continueOnError %t env %s timeout %s", gt, refName, continueOnError, env, wantTimeout)
			}
			return nil
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config("build", "staging", 7, true),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, task+"ref_name", "build"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, task+"environment.STAGE_NAME", "staging"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, task+"override_inputs.TimeoutInMinutes", "7"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, gate+"continue_on_error", "true"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, gate+"ref_name", "gate-build"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, gate+"environment.GATE_NAME", "staging"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, gate+"override_inputs.TimeoutInMinutes", "7"),
					// No approvals-and-checks configuration injected a check into the gate task.
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, gate+"check_config.id"),
					live("build", "staging", 7, true),
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config("build", "staging", 7, true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      releaseDefinitionExtNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config("deploy", "production", 12, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, task+"ref_name", "deploy"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, task+"environment.STAGE_NAME", "production"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, task+"override_inputs.TimeoutInMinutes", "12"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, gate+"continue_on_error", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, gate+"ref_name", "gate-deploy"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, gate+"environment.GATE_NAME", "production"),
					live("deploy", "production", 12, false),
				),
			},
			{Config: config("deploy", "production", 12, false), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
