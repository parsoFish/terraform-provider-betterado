//go:build (all || resource_servicehook_bamboo_queue_build) && !exclude_resource_servicehook_bamboo_queue_build

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const bambooQueueBuildType = "betterado_servicehook_bamboo_queue_build"

func bambooQueueBuildConfig(projectID, serverURL, username, password, plan, justification, status, branch string) string {
	extra := ""
	if status != "" {
		extra += fmt.Sprintf("  status = %q\n", status)
	}
	if justification != "" {
		extra += fmt.Sprintf("  business_justification = %q\n", justification)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_bamboo_queue_build" "test" {
  publisher_id    = "tfs"
  event_type      = "git.push"
  server_base_url = %[2]q
  username        = %[3]q
  password        = %[4]q
  plan_name       = %[5]q
%[6]s
  publisher_inputs = {
    projectId = %[1]q
    branch    = %[7]q
  }
}
`, projectID, serverURL, username, password, plan, extra, branch)
}

// TestAccServicehookBambooQueueBuild_basic covers create with every input set,
// read-back from the service, idempotency, an in-place update of every input,
// import, and destroy (servicehook-124). The service stores the subscription
// without contacting the Bamboo server, so placeholder values do.
func TestAccServicehookBambooQueueBuild_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	node := bambooQueueBuildType + ".test"

	servicehookConsumerActionTest{
		resourceType: bambooQueueBuildType,
		node:         node,
		consumer:     "bamboo",
		action:       "queueBuild",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-bamboo-queue-build",
		configA:      bambooQueueBuildConfig(projectID, "https://bamboo.example.com", "builder", "first-password", "PROJ-PLAN", "queues the nightly build", "", "refs/heads/main"),
		configB:      bambooQueueBuildConfig(projectID, "http://bamboo.internal.example.com:8085/bamboo", "other-builder", "second-password", "PROJ-OTHER", "queues the release build", "disabledByUser", "refs/heads/release"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "server_base_url", "https://bamboo.example.com"),
			resource.TestCheckResourceAttr(node, "username", "builder"),
			resource.TestCheckResourceAttr(node, "password", "first-password"),
			resource.TestCheckResourceAttr(node, "plan_name", "PROJ-PLAN"),
			resource.TestCheckResourceAttr(node, "business_justification", "queues the nightly build"),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "server_base_url", "http://bamboo.internal.example.com:8085/bamboo"),
			resource.TestCheckResourceAttr(node, "username", "other-builder"),
			resource.TestCheckResourceAttr(node, "password", "second-password"),
			resource.TestCheckResourceAttr(node, "plan_name", "PROJ-OTHER"),
			resource.TestCheckResourceAttr(node, "business_justification", "queues the release build"),
		},
		serviceA: map[string]string{
			"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "planName": "PROJ-PLAN",
			"businessJustification": "queues the nightly build",
		},
		serviceB: map[string]string{
			"serverBaseUrl": "http://bamboo.internal.example.com:8085/bamboo", "username": "other-builder", "planName": "PROJ-OTHER",
			"businessJustification": "queues the release build",
		},
		importKeys:   []string{"server_base_url", "username", "plan_name"},
		importIgnore: []string{"password"},
	}.run(t)
}

// TestAccServicehookBambooQueueBuild_eventTypes creates one subscription for
// each of the three event types the Bamboo action supports, then removes the
// optional justification from one of them.
func TestAccServicehookBambooQueueBuild_eventTypes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	hcl := func(label, eventType, publisherInputs, extra string) string {
		return fmt.Sprintf(`
resource %[1]q %[2]q {
  publisher_id    = "tfs"
  event_type      = %[3]q
  server_base_url = "https://bamboo.example.com"
  username        = "builder"
  password        = "not-a-real-password"
  plan_name       = "PROJ-PLAN"
%[6]s
  publisher_inputs = {
    projectId = %[4]q
%[5]s
  }
}
`, bambooQueueBuildType, label, eventType, projectID, publisherInputs, extra)
	}
	config := func(justification string) string {
		extra := ""
		if justification != "" {
			extra = fmt.Sprintf("  business_justification = %q", justification)
		}
		return hcl("push", "git.push", "", extra) +
			hcl("build", "build.complete", `    buildStatus = "Succeeded"`, "") +
			hcl("tfvc", "tfvc.checkin", fmt.Sprintf(`    path = "$/%s"`, SharedFixtureProjectName), "")
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookConsumerActionDestroyed(bambooQueueBuildType),
		Steps: []resource.TestStep{
			{
				Config: config("note"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(bambooQueueBuildType+".push", "event_type", "git.push"),
					resource.TestCheckResourceAttr(bambooQueueBuildType+".push", "business_justification", "note"),
					resource.TestCheckResourceAttr(bambooQueueBuildType+".build", "event_type", "build.complete"),
					resource.TestCheckResourceAttr(bambooQueueBuildType+".build", "publisher_inputs.buildStatus", "Succeeded"),
					resource.TestCheckResourceAttr(bambooQueueBuildType+".tfvc", "event_type", "tfvc.checkin"),
					resource.TestCheckResourceAttr(bambooQueueBuildType+".tfvc", "publisher_inputs.path", "$/"+SharedFixtureProjectName),
					checkServicehookConsumerActionOnService(bambooQueueBuildType+".build", "bamboo", "queueBuild", "build.complete",
						"enabled", map[string]string{"planName": "PROJ-PLAN"}),
					checkServicehookConsumerActionOnService(bambooQueueBuildType+".tfvc", "bamboo", "queueBuild", "tfvc.checkin",
						"enabled", map[string]string{"planName": "PROJ-PLAN"}),
				),
			},
			{Config: config("note"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(""),
				Check:  resource.TestCheckNoResourceAttr(bambooQueueBuildType+".push", "business_justification"),
			},
			{Config: config(""), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookBambooQueueBuild_planValidation checks that an event type
// the action does not support and a server URL that is not http or https are
// rejected at plan time.
func TestAccServicehookBambooQueueBuild_planValidation(t *testing.T) {
	const base = `
resource "betterado_servicehook_bamboo_queue_build" "test" {
  publisher_id    = "tfs"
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
				ExpectError: regexp.MustCompile(`(?s)must be an absolute http or https URL`),
			},
		},
	})
}
