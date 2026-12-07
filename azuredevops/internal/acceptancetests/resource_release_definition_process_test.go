//go:build (all || resource_release_definition) && !exclude_resource_release_definition

package acceptancetests

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionProcessValues are the values of the process parameters of the process parameter tests.
type releaseDefinitionProcessValues struct {
	label      string
	required   bool
	options    string
	aliases    string
	verb       string
	selector   string
	sources    string
	secondName string
}

func releaseDefinitionProcessDefaults() releaseDefinitionProcessValues {
	return releaseDefinitionProcessValues{
		label:      "Deployment region",
		required:   true,
		options:    `{ west = "West Europe", east = "East US" }`,
		aliases:    `["zone", "area"]`,
		verb:       "POST",
		selector:   "jsonpath:$.value[*]",
		secondName: "mode",
		sources: `
        {
          auth_key     = "regions-auth"
          endpoint     = "/regions/list"
          key_selector = "jsonpath:$.key"
          selector     = "jsonpath:$.value[*]"
          target       = "region"
        },
        {
          target = "mode"
        }`,
	}
}

// releaseDefinitionProcessStageHCL is a stage deployable without an agent, whose process parameters carry every attribute
// added by the process parameter work, and with the stage name and rank of the arguments.
func releaseDefinitionProcessStageHCL(stageName string, rank int, v releaseDefinitionProcessValues) string {
	return fmt.Sprintf(`
  stages = [{
    name = %[1]q
    rank = %[2]d

    condition = [{
      condition_type = "event"
      name           = "ReleaseStarted"
    }]

    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = "runOnServer"
    }]

    process_parameters = [{
      input = [
        {
          name                  = "region"
          default_value         = "west"
          parameter_type        = "pickList"
          aliases               = %[5]s
          group_name            = "Placement"
          help_markdown         = "Where the **release** is deployed."
          label                 = %[3]q
          options               = %[4]s
          properties            = { EditableOptions = "True" }
          required              = %[6]t
          validation_expression = "isUrl()"
          validation_message    = "Not a url."
          visible_rule          = "mode = fast"
        },
        {
          name           = %[10]q
          default_value  = "fast"
          parameter_type = "string"
        },
      ]
      data_source_binding = [{
        data_source_name = "ListRegions"
        endpoint_url     = "https://example.invalid/regions"
        request_content  = "{\"all\":true}"
        request_verb     = %[7]q
        result_selector  = %[8]q
        result_template  = "{\"Value\":\"{{{name}}}\",\"DisplayValue\":\"{{{displayName}}}\"}"
        target           = "region"
      }]
      source_definition = [%[9]s
      ]
    }]
%[11]s
  }]
  force_delete = true
`, stageName, rank, v.label, v.options, v.aliases, v.required, v.verb, v.selector, v.sources, v.secondName, releaseDefinitionExtApprovals)
}

// releaseDefinitionProcessCheckLive asserts what the service holds for the process parameters of the single stage.
func releaseDefinitionProcessCheckLive(label string, required bool, optionCount, aliasCount, sourceCount int, verb string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := releaseDefinitionExtLiveDefinition(s)
		if err != nil {
			return err
		}
		if def.Environments == nil || len(*def.Environments) != 1 {
			return fmt.Errorf("expected one stage on the service, got %v", def.Environments)
		}
		pp := (*def.Environments)[0].ProcessParameters
		if pp == nil || pp.Inputs == nil || len(*pp.Inputs) != 2 {
			return fmt.Errorf("service holds process parameters %+v, want two inputs", pp)
		}
		input := (*pp.Inputs)[0]
		if converter.ToString(input.Label, "") != label {
			return fmt.Errorf("service holds label %v, want %q", input.Label, label)
		}
		if converter.ToBool(input.Required, false) != required {
			return fmt.Errorf("service holds required %v, want %t", input.Required, required)
		}
		if input.Options == nil || len(*input.Options) != optionCount {
			return fmt.Errorf("service holds options %v, want %d", input.Options, optionCount)
		}
		if input.Aliases == nil || len(*input.Aliases) != aliasCount {
			return fmt.Errorf("service holds aliases %v, want %d", input.Aliases, aliasCount)
		}
		if input.Validation == nil || converter.ToString(input.Validation.Expression, "") != "isUrl()" {
			return fmt.Errorf("service holds validation %+v, want the expression isUrl()", input.Validation)
		}
		if pp.DataSourceBindings == nil || len(*pp.DataSourceBindings) != 1 || converter.ToString((*pp.DataSourceBindings)[0].RequestVerb, "") != verb {
			return fmt.Errorf("service holds bindings %+v, want one with the verb %s", pp.DataSourceBindings, verb)
		}
		if pp.SourceDefinitions == nil || len(*pp.SourceDefinitions) != sourceCount {
			return fmt.Errorf("service holds source definitions %+v, want %d", pp.SourceDefinitions, sourceCount)
		}
		return nil
	}
}

// TestAccReleaseDefinition_processParameters covers the process parameters of a stage: the definition of an input, the
// request attributes of a data source binding and the source definitions, plus the stage name and rank validators.
// Non-default values are read back, changed, and imported.
func TestAccReleaseDefinition_processParameters(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(stageName string, rank int, v releaseDefinitionProcessValues) string {
		return releaseDefinitionExtConfig(name, fixture, "", "", releaseDefinitionProcessStageHCL(stageName, rank, v))
	}
	first := releaseDefinitionProcessDefaults()
	second := releaseDefinitionProcessDefaults()
	second.label = "Target region"
	second.required = false
	second.options = `{ north = "North Europe" }`
	second.aliases = `["area"]`
	second.verb = "GET"
	second.selector = "jsonpath:$.items[*]"
	second.sources = `
        {
          endpoint = "/zones/list"
          target   = "mode"
        }`

	input := "stages.0.process_parameters.0.input.0."
	binding := "stages.0.process_parameters.0.data_source_binding.0."
	source := "stages.0.process_parameters.0.source_definition."

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			// What the service rejects is rejected at plan time.
			{Config: config("", 1, first), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)name.*string\s+length\s+must\s+be\s+at\s+least\s+1`)},
			{Config: config("Production", 0, first), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)rank.*must\s+be\s+at\s+least\s+1`)},
			{
				Config: config("Production", 1, first),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"name", "region"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"aliases.#", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"aliases.0", "zone"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"group_name", "Placement"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"help_markdown", "Where the **release** is deployed."),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"label", "Deployment region"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"options.%", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"options.west", "West Europe"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"properties.EditableOptions", "True"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"required", "true"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"validation_expression", "isUrl()"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"validation_message", "Not a url."),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"visible_rule", "mode = fast"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.input.1.name", "mode"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.input.1.required", "false"),
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, "stages.0.process_parameters.0.input.1.label"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, binding+"request_content", `{"all":true}`),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, binding+"request_verb", "POST"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, binding+"result_selector", "jsonpath:$.value[*]"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, binding+"result_template", `{"Value":"{{{name}}}","DisplayValue":"{{{displayName}}}"}`),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, binding+"target", "region"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"#", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"0.auth_key", "regions-auth"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"0.endpoint", "/regions/list"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"0.key_selector", "jsonpath:$.key"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"0.selector", "jsonpath:$.value[*]"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"0.target", "region"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"1.target", "mode"),
					releaseDefinitionProcessCheckLive("Deployment region", true, 2, 2, 2, "POST"),
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config("Production", 1, first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            releaseDefinitionExtNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_delete"},
			},
			{
				Config: config("Production", 1, second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"label", "Target region"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"required", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"options.%", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"options.north", "North Europe"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"aliases.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, binding+"request_verb", "GET"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, binding+"result_selector", "jsonpath:$.items[*]"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, source+"0.endpoint", "/zones/list"),
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, source+"0.auth_key"),
					releaseDefinitionProcessCheckLive("Target region", false, 1, 1, 1, "GET"),
				),
			},
			{Config: config("Production", 1, second), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// releaseDefinitionProcessScheduleStageHCL is a stage with a schedule at the boundary values of the validators, a real
// approver before the deployment and an agent-less phase.
func releaseDefinitionProcessScheduleStageHCL(approverID string, days, hours, minutes int) string {
	return fmt.Sprintf(`
  stages = [{
    name = "Production"
    rank = 1

    condition = [{
      condition_type = "event"
      name           = "ReleaseStarted"
    }]

    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = "runOnServer"
    }]

    schedule = [{
      days_to_release = %[2]d
      start_hours     = %[3]d
      start_minutes   = %[4]d
      time_zone_id    = "UTC"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id   = %[1]q
        rank = 1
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
  force_delete = true
`, approverID, days, hours, minutes)
}

// TestAccReleaseDefinition_stageScheduleApprover covers the bounds of the stage schedule (days bitmask, hour, minute),
// which the validators accept up to their limits and reject beyond, and the display and unique name the service reports for
// the identity of an approver.
func TestAccReleaseDefinition_stageScheduleApprover(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(days, hours, minutes int) string {
		return releaseDefinitionExtConfig(name, fixture, "", "", releaseDefinitionProcessScheduleStageHCL(fixture.ApproverID, days, hours, minutes))
	}
	approver := "stages.0.pre_deploy_approval.0.approver.0."
	checkLive := func(days, hours, minutes int) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			def, err := releaseDefinitionExtLiveDefinition(s)
			if err != nil {
				return err
			}
			env := (*def.Environments)[0]
			if env.Schedules == nil || len(*env.Schedules) != 1 {
				return fmt.Errorf("service holds schedules %v, want one", env.Schedules)
			}
			schedule := (*env.Schedules)[0]
			if converter.ToInt(schedule.StartHours, -1) != hours || converter.ToInt(schedule.StartMinutes, -1) != minutes {
				return fmt.Errorf("service holds the time %v:%v, want %d:%d", schedule.StartHours, schedule.StartMinutes, hours, minutes)
			}
			if live := converter.ToString((*string)(schedule.DaysToRelease), ""); live != strconv.Itoa(days) {
				return fmt.Errorf("service holds days %q, want %d", live, days)
			}
			step := (*env.PreDeployApprovals.Approvals)[0]
			if step.Approver == nil || converter.ToString(step.Approver.DisplayName, "") == "" {
				return fmt.Errorf("service holds no display name for the approver: %+v", step.Approver)
			}
			return resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(releaseDefinitionExtNode, approver+"display_name", *step.Approver.DisplayName),
				resource.TestCheckResourceAttr(releaseDefinitionExtNode, approver+"unique_name", converter.ToString(step.Approver.UniqueName, "")),
			)(s)
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{Config: config(0, 3, 0), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)days_to_release.*must\s+be\s+between\s+1\s+and\s+127`)},
			{Config: config(128, 3, 0), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)days_to_release.*must\s+be\s+between\s+1\s+and\s+127`)},
			{Config: config(65, 24, 0), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)start_hours.*must\s+be\s+between\s+0\s+and\s+23`)},
			{Config: config(65, 3, 60), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)start_minutes.*must\s+be\s+between\s+0\s+and\s+59`)},
			{
				Config: config(65, 23, 59),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.schedule.0.days_to_release", "65"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.schedule.0.start_hours", "23"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.schedule.0.start_minutes", "59"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, approver+"id", fixture.ApproverID),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, approver+"display_name"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, approver+"unique_name"),
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, "stages.0.post_deploy_approval.0.approver.0.display_name"),
					checkLive(65, 23, 59),
				),
			},
			{Config: config(65, 23, 59), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            releaseDefinitionExtNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_delete"},
			},
			{
				Config: config(2, 0, 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.schedule.0.days_to_release", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.schedule.0.start_minutes", "1"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, approver+"display_name"),
					checkLive(2, 0, 1),
				),
			},
			{Config: config(2, 0, 1), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
