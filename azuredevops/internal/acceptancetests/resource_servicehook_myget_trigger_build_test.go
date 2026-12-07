//go:build (all || resource_servicehook_myget_trigger_build) && !exclude_resource_servicehook_myget_trigger_build

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const mygetTriggerBuildType = "betterado_servicehook_myget_trigger_build"

func mygetTriggerBuildConfig(projectID, feedID, sourceID, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_myget_trigger_build" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[5]s

  publisher_inputs = {
    projectId = %[1]q
  }

  feed_id                = %[2]q
  build_source_id        = %[3]q
  business_justification = %[4]q
}
`, projectID, feedID, sourceID, justification, statusLine)
}

// TestAccServicehookMygetTriggerBuild_basic covers create, read-back from the
// service, idempotency, an in-place update, import, and destroy (servicehook-131).
func TestAccServicehookMygetTriggerBuild_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := mygetTriggerBuildType + ".test"
	feedA, feedB := strings.ToLower(name), strings.ToLower(name)+"-b"
	sourceA, sourceB := uuid.NewString(), uuid.NewString()

	servicehookConsumerActionTest{
		resourceType: mygetTriggerBuildType,
		node:         node,
		consumer:     "myGet",
		action:       "triggerBuild",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-myget-trigger-build",
		configA:      mygetTriggerBuildConfig(projectID, feedA, sourceA, "first "+name, ""),
		configB:      mygetTriggerBuildConfig(projectID, feedB, sourceB, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "feed_id", feedA),
			resource.TestCheckResourceAttr(node, "build_source_id", sourceA),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "feed_id", feedB),
			resource.TestCheckResourceAttr(node, "build_source_id", sourceB),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:   map[string]string{"feedId": feedA, "buildSourceId": sourceA, "businessJustification": "first " + name},
		serviceB:   map[string]string{"feedId": feedB, "buildSourceId": sourceB, "businessJustification": "second " + name},
		importKeys: []string{"feed_id", "build_source_id"},
	}.run(t)
}

// TestAccServicehookMygetTriggerBuild_planValidation covers the plan-time
// rejection of a build source that is not a GUID and of an event type the
// action does not support.
func TestAccServicehookMygetTriggerBuild_planValidation(t *testing.T) {
	config := func(event, source string) string {
		return fmt.Sprintf(`
resource "betterado_servicehook_myget_trigger_build" "test" {
  publisher_id    = "tfs"
  event_type      = %q
  feed_id         = "my-feed"
  build_source_id = %q
}
`, event, source)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("git.push", "12345"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)build_source_id`)},
			{Config: config("build.complete", uuid.NewString()), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)event_type`)},
		},
	})
}
