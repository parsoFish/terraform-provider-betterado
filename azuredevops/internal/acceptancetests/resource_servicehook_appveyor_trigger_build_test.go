//go:build (all || resource_servicehook_appveyor_trigger_build) && !exclude_resource_servicehook_appveyor_trigger_build

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const appveyorTriggerBuildType = "betterado_servicehook_appveyor_trigger_build"

func appveyorTriggerBuildConfig(projectID, branch, webhookID, projectName, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_appveyor_trigger_build" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[6]s

  publisher_inputs = {
    projectId = %[1]q
    branch    = %[2]q
  }

  webhook_id             = %[3]q
  project_name           = %[4]q
  business_justification = %[5]q
}
`, projectID, branch, webhookID, projectName, justification, statusLine)
}

// TestAccServicehookAppveyorTriggerBuild_basic covers create, read-back from the
// service, idempotency, an in-place update of every input and of the status,
// import, and destroy (servicehook-118).
func TestAccServicehookAppveyorTriggerBuild_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := appveyorTriggerBuildType + ".test"

	servicehookConsumerActionTest{
		resourceType: appveyorTriggerBuildType,
		node:         node,
		consumer:     "appVeyor",
		action:       "triggerBuild",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-appveyor-trigger-build",
		configA:      appveyorTriggerBuildConfig(projectID, "refs/heads/main", "hook-"+name, "project-"+name, "first "+name, ""),
		configB:      appveyorTriggerBuildConfig(projectID, "refs/heads/release", "hook2-"+name, "project2-"+name, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "publisher_inputs.branch", "refs/heads/main"),
			resource.TestCheckResourceAttr(node, "webhook_id", "hook-"+name),
			resource.TestCheckResourceAttr(node, "project_name", "project-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.branch", "refs/heads/release"),
			resource.TestCheckResourceAttr(node, "webhook_id", "hook2-"+name),
			resource.TestCheckResourceAttr(node, "project_name", "project2-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:   map[string]string{"webHookId": "hook-" + name, "projectName": "project-" + name, "businessJustification": "first " + name},
		serviceB:   map[string]string{"webHookId": "hook2-" + name, "projectName": "project2-" + name, "businessJustification": "second " + name},
		importKeys: []string{"webhook_id", "project_name"},
	}.run(t)
}

// TestAccServicehookAppveyorTriggerBuild_planValidation covers the plan-time
// rejection of what the service would reject.
func TestAccServicehookAppveyorTriggerBuild_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_appveyor_trigger_build" "test" {
  publisher_id = "tfs"
  event_type   = "build.complete"
  webhook_id   = "x"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)event_type.*git\.push`),
			},
			{
				Config: `
resource "betterado_servicehook_appveyor_trigger_build" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  webhook_id   = ""
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)webhook_id`),
			},
		},
	})
}
