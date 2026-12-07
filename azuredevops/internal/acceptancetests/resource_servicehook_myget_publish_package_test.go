//go:build (all || resource_servicehook_myget_publish_package) && !exclude_resource_servicehook_myget_publish_package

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

const mygetPublishPackageType = "betterado_servicehook_myget_publish_package"

func mygetPublishPackageConfig(projectID, feedID, sourceID, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_myget_publish_package" "test" {
  publisher_id = "tfs"
  event_type   = "build.complete"
  %[5]s

  publisher_inputs = {
    projectId = %[1]q
  }

  feed_id                = %[2]q
  package_source_id      = %[3]q
  business_justification = %[4]q
}
`, projectID, feedID, sourceID, justification, statusLine)
}

// TestAccServicehookMygetPublishPackage_basic covers create, read-back from the
// service, idempotency, an in-place update, import, and destroy (servicehook-130).
func TestAccServicehookMygetPublishPackage_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := mygetPublishPackageType + ".test"
	feedA, feedB := strings.ToLower(name), strings.ToLower(name)+"-b"
	sourceA, sourceB := uuid.NewString(), uuid.NewString()

	servicehookConsumerActionTest{
		resourceType: mygetPublishPackageType,
		node:         node,
		consumer:     "myGet",
		action:       "publishPackage",
		eventType:    "build.complete",
		evidence:     "acceptance-resource-servicehook-myget-publish-package",
		configA:      mygetPublishPackageConfig(projectID, feedA, sourceA, "first "+name, ""),
		configB:      mygetPublishPackageConfig(projectID, feedB, sourceB, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "feed_id", feedA),
			resource.TestCheckResourceAttr(node, "package_source_id", sourceA),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "feed_id", feedB),
			resource.TestCheckResourceAttr(node, "package_source_id", sourceB),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:   map[string]string{"feedId": feedA, "packageSourceId": sourceA, "businessJustification": "first " + name},
		serviceB:   map[string]string{"feedId": feedB, "packageSourceId": sourceB, "businessJustification": "second " + name},
		importKeys: []string{"feed_id", "package_source_id"},
	}.run(t)
}

// TestAccServicehookMygetPublishPackage_planValidation covers the plan-time
// rejection of a package source that is not a GUID and of a bad feed id.
func TestAccServicehookMygetPublishPackage_planValidation(t *testing.T) {
	config := func(feed, source string) string {
		return fmt.Sprintf(`
resource "betterado_servicehook_myget_publish_package" "test" {
  publisher_id      = "tfs"
  event_type        = "build.complete"
  feed_id           = %q
  package_source_id = %q
}
`, feed, source)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("my-feed", "not-a-guid"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)package_source_id`)},
			{Config: config("My Feed", uuid.NewString()), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)feed_id`)},
		},
	})
}
