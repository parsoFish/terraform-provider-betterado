//go:build (all || resource_servicehook_jenkins_trigger_git_build) && !exclude_resource_servicehook_jenkins_trigger_git_build

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const jenkinsTriggerGitBuildType = "betterado_servicehook_jenkins_trigger_git_build"

func jenkinsTriggerGitBuildConfig(projectID, eventType, url, user, password, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_jenkins_trigger_git_build" "test" {
  publisher_id = "tfs"
  event_type   = %[2]q
  %[7]s

  publisher_inputs = {
    projectId = %[1]q
  }

  server_base_url        = %[3]q
  username               = %[4]q
  password               = %[5]q
  business_justification = %[6]q
}
`, projectID, eventType, url, user, password, justification, statusLine)
}

// TestAccServicehookJenkinsTriggerGitBuild_basic covers create, read-back from
// the service, idempotency, an in-place update of every input and of the
// status, import, and destroy (servicehook-128).
func TestAccServicehookJenkinsTriggerGitBuild_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := jenkinsTriggerGitBuildType + ".test"
	urlA, urlB := "https://"+name+".example.com", "https://"+name+"-b.example.com"

	servicehookConsumerActionTest{
		resourceType: jenkinsTriggerGitBuildType,
		node:         node,
		consumer:     "jenkins",
		action:       "triggerGitBuild",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-jenkins-trigger-git-build",
		configA:      jenkinsTriggerGitBuildConfig(projectID, "git.push", urlA, "ci-a", "pw-a", "first "+name, ""),
		configB:      jenkinsTriggerGitBuildConfig(projectID, "git.push", urlB, "ci-b", "pw-b", "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
			resource.TestCheckResourceAttr(node, "server_base_url", urlA),
			resource.TestCheckResourceAttr(node, "username", "ci-a"),
			resource.TestCheckResourceAttr(node, "password", "pw-a"),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "server_base_url", urlB),
			resource.TestCheckResourceAttr(node, "username", "ci-b"),
			resource.TestCheckResourceAttr(node, "password", "pw-b"),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"serverBaseUrl": urlA, "username": "ci-a", "businessJustification": "first " + name},
		serviceB:     map[string]string{"serverBaseUrl": urlB, "username": "ci-b", "businessJustification": "second " + name},
		importKeys:   []string{"server_base_url", "username"},
		importIgnore: []string{"password"},
	}.run(t)
}

// TestAccServicehookJenkinsTriggerGitBuild_planValidation covers the plan-time
// rejection of an event the action does not support and of a URL without a scheme.
func TestAccServicehookJenkinsTriggerGitBuild_planValidation(t *testing.T) {
	config := func(event, url string) string {
		return fmt.Sprintf(`
resource "betterado_servicehook_jenkins_trigger_git_build" "test" {
  publisher_id    = "tfs"
  event_type      = %q
  server_base_url = %q
  username        = "ci"
  password        = "pw"
}
`, event, url)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("build.complete", "https://jenkins.example.com"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)event_type`)},
			{Config: config("git.push", "jenkins.example.com"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)absolute http or https URL`)},
		},
	})
}
