//go:build (all || resource_servicehook_bamboo_queue_build) && !exclude_resource_servicehook_bamboo_queue_build

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const bambooType = "betterado_servicehook_bamboo_queue_build"

// hclBambooQueueBuild renders one subscription in the shared fixture project.
func hclBambooQueueBuild(name, projectID, eventType, publisherInputs, extra string) string {
	return fmt.Sprintf(`
resource %[1]q %[2]q {
  event_type      = %[4]q
  server_base_url = "https://bamboo.example.com"
  username        = "builder"
  password        = "not-a-real-password"
  plan_name       = "PROJ-PLAN"
  publisher_inputs = {
    projectId = %[3]q
%[5]s
  }
%[6]s
}
`, bambooType, name, projectID, eventType, publisherInputs, extra)
}

// TestAccServicehookBambooQueueBuild_basic creates a subscription for git.push
// with every attribute set to a non-default value, checks it on the service,
// updates every attribute, imports it, and checks it is gone after destroy.
// The Bamboo values are placeholders: the service accepts them at create.
func TestAccServicehookBambooQueueBuild_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	node := bambooType + ".test"

	before := fmt.Sprintf(`
resource %[1]q "test" {
  event_type             = "git.push"
  server_base_url        = "https://bamboo.example.com"
  username               = "builder"
  password               = "first-password"
  plan_name              = "PROJ-PLAN"
  business_justification = "queues the nightly build"
  publisher_inputs = {
    projectId = %[2]q
    branch    = "refs/heads/main"
  }
}
`, bambooType, projectID)
	after := fmt.Sprintf(`
resource %[1]q "test" {
  event_type             = "git.push"
  server_base_url        = "http://bamboo.internal.example.com:8085/bamboo"
  username               = "other-builder"
  password               = "second-password"
  plan_name              = "PROJ-OTHER"
  business_justification = "queues the release build"
  status                 = "disabledByUser"
  publisher_inputs = {
    projectId = %[2]q
    branch    = "refs/heads/release"
  }
}
`, bambooType, projectID)
	removed := fmt.Sprintf(`
resource %[1]q "test" {
  event_type      = "git.push"
  server_base_url = "http://bamboo.internal.example.com:8085/bamboo"
  username        = "other-builder"
  password        = "second-password"
  plan_name       = "PROJ-OTHER"
  publisher_inputs = {
    projectId = %[2]q
  }
}
`, bambooType, projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             hooksTypedDestroyed(bambooType),
		Steps: []resource.TestStep{
			{
				Config: before,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
					resource.TestCheckResourceAttr(node, "event_type", "git.push"),
					resource.TestCheckResourceAttr(node, "server_base_url", "https://bamboo.example.com"),
					resource.TestCheckResourceAttr(node, "username", "builder"),
					resource.TestCheckResourceAttr(node, "password", "first-password"),
					resource.TestCheckResourceAttr(node, "plan_name", "PROJ-PLAN"),
					resource.TestCheckResourceAttr(node, "business_justification", "queues the nightly build"),
					resource.TestCheckResourceAttr(node, "status", "enabled"),
					resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
					resource.TestCheckResourceAttr(node, "publisher_inputs.branch", "refs/heads/main"),
					resource.TestCheckResourceAttr(node, "publisher_inputs.%", "2"),
					resource.TestCheckResourceAttrSet(node, "event_description"),
					resource.TestCheckResourceAttrSet(node, "action_description"),
					hooksTypedOnService(node, "acceptance-resource-servicehook-bamboo-queue-build", "bamboo", "queueBuild", "git.push", map[string]string{
						"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "planName": "PROJ-PLAN",
						"businessJustification": "queues the nightly build",
					}, "password", "first-password"),
				),
			},
			{Config: before, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: after,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(node, "server_base_url", "http://bamboo.internal.example.com:8085/bamboo"),
					resource.TestCheckResourceAttr(node, "username", "other-builder"),
					resource.TestCheckResourceAttr(node, "password", "second-password"),
					resource.TestCheckResourceAttr(node, "plan_name", "PROJ-OTHER"),
					resource.TestCheckResourceAttr(node, "business_justification", "queues the release build"),
					resource.TestCheckResourceAttr(node, "status", "disabledByUser"),
					resource.TestCheckResourceAttr(node, "publisher_inputs.branch", "refs/heads/release"),
					hooksTypedOnService(node, "acceptance-resource-servicehook-bamboo-queue-build", "bamboo", "queueBuild", "git.push", map[string]string{
						"serverBaseUrl": "http://bamboo.internal.example.com:8085/bamboo", "username": "other-builder", "planName": "PROJ-OTHER",
						"businessJustification": "queues the release build",
					}, "password", "second-password"),
				),
			},
			{Config: after, PlanOnly: true, ExpectNonEmptyPlan: false},
			hooksTypedImportStep(node, "password"),
			{
				// Removing an optional attribute removes it on the service; the computed status keeps its value.
				Config: removed,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(node, "business_justification"),
					resource.TestCheckNoResourceAttr(node, "publisher_inputs.branch"),
					resource.TestCheckResourceAttr(node, "status", "disabledByUser"),
					hooksTypedAbsentOnService(node, "businessJustification"),
				),
			},
			{Config: removed, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookBambooQueueBuild_eventTypes creates one subscription for
// each of the three event types the Bamboo action supports.
func TestAccServicehookBambooQueueBuild_eventTypes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	config := hclBambooQueueBuild("push", projectID, "git.push", "", "") +
		hclBambooQueueBuild("build", projectID, "build.complete", `    buildStatus = "Succeeded"`, "") +
		hclBambooQueueBuild("tfvc", projectID, "tfvc.checkin", fmt.Sprintf(`    path = "$/%s"`, SharedFixtureProjectName), "")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             hooksTypedDestroyed(bambooType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(bambooType+".push", "event_type", "git.push"),
					resource.TestCheckResourceAttr(bambooType+".build", "event_type", "build.complete"),
					resource.TestCheckResourceAttr(bambooType+".build", "publisher_inputs.buildStatus", "Succeeded"),
					resource.TestCheckResourceAttr(bambooType+".tfvc", "event_type", "tfvc.checkin"),
					resource.TestCheckResourceAttr(bambooType+".tfvc", "publisher_inputs.path", "$/"+SharedFixtureProjectName),
					hooksTypedOnService(bambooType+".build", "acceptance-resource-servicehook-bamboo-queue-build", "bamboo", "queueBuild", "build.complete",
						map[string]string{"planName": "PROJ-PLAN"}, "password", "not-a-real-password"),
					hooksTypedOnService(bambooType+".tfvc", "acceptance-resource-servicehook-bamboo-queue-build", "bamboo", "queueBuild", "tfvc.checkin",
						map[string]string{"planName": "PROJ-PLAN"}, "password", "not-a-real-password"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookBambooQueueBuild_planValidation checks the attributes the
// service would reject are rejected at plan time.
func TestAccServicehookBambooQueueBuild_planValidation(t *testing.T) {
	const base = `
resource "betterado_servicehook_bamboo_queue_build" "test" {
  event_type      = %q
  server_base_url = %q
  username        = "builder"
  password        = "not-a-real-password"
  plan_name       = "PROJ-PLAN"
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      fmt.Sprintf(base, "workitem.created", "https://bamboo.example.com"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)event_type.*value must be one of`),
			},
			{
				Config:      fmt.Sprintf(base, "git.push", "ftp://bamboo.example.com"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`server_base_url must be an http:// or https:// URL`),
			},
		},
	})
}
