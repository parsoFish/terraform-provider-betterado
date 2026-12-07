//go:build (all || resource_servicehook_jenkins_trigger_generic_build) && !exclude_resource_servicehook_jenkins_trigger_generic_build

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const jenkinsTriggerGenericBuildType = "betterado_servicehook_jenkins_trigger_generic_build"

func jenkinsTriggerGenericBuildConfig(projectID, url, user, password, build, authToken string, parameterized bool, params, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_jenkins_trigger_generic_build" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[9]s

  publisher_inputs = {
    projectId = %[1]q
  }

  server_base_url     = %[2]q
  username            = %[3]q
  password            = %[4]q
  build_name          = %[5]q
  build_auth_token    = %[6]q
  build_parameterized = %[7]t
  build_params        = %[8]q
}
`, projectID, url, user, password, build, authToken, parameterized, params, statusLine)
}

// TestAccServicehookJenkinsTriggerGenericBuild_basic covers create, read-back
// from the service, idempotency, an in-place update of every input and of the
// status, import, and destroy (servicehook-127).
func TestAccServicehookJenkinsTriggerGenericBuild_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := jenkinsTriggerGenericBuildType + ".test"
	urlA, urlB := "https://"+name+".example.com", "https://"+name+"-b.example.com"

	servicehookConsumerActionTest{
		resourceType: jenkinsTriggerGenericBuildType,
		node:         node,
		consumer:     "jenkins",
		action:       "triggerGenericBuild",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-jenkins-trigger-generic-build",
		configA:      jenkinsTriggerGenericBuildConfig(projectID, urlA, "ci-a", "pw-a", "build-"+name, "token-a", true, "branch:main", ""),
		configB:      jenkinsTriggerGenericBuildConfig(projectID, urlB, "ci-b", "pw-b", "build-"+name+"-b", "token-b", false, "branch:release\nenv:prod", "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
			resource.TestCheckResourceAttr(node, "server_base_url", urlA),
			resource.TestCheckResourceAttr(node, "username", "ci-a"),
			resource.TestCheckResourceAttr(node, "password", "pw-a"),
			resource.TestCheckResourceAttr(node, "build_name", "build-"+name),
			resource.TestCheckResourceAttr(node, "build_auth_token", "token-a"),
			resource.TestCheckResourceAttr(node, "build_parameterized", "true"),
			resource.TestCheckResourceAttr(node, "build_params", "branch:main"),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "server_base_url", urlB),
			resource.TestCheckResourceAttr(node, "username", "ci-b"),
			resource.TestCheckResourceAttr(node, "password", "pw-b"),
			resource.TestCheckResourceAttr(node, "build_name", "build-"+name+"-b"),
			resource.TestCheckResourceAttr(node, "build_auth_token", "token-b"),
			resource.TestCheckResourceAttr(node, "build_parameterized", "false"),
			resource.TestCheckResourceAttr(node, "build_params", "branch:release\nenv:prod"),
		},
		serviceA:     map[string]string{"serverBaseUrl": urlA, "username": "ci-a", "buildName": "build-" + name, "buildParams": "branch:main"},
		serviceB:     map[string]string{"serverBaseUrl": urlB, "username": "ci-b", "buildName": "build-" + name + "-b", "buildParams": "branch:release\nenv:prod"},
		importKeys:   []string{"server_base_url", "build_name"},
		importIgnore: []string{"password", "build_auth_token"},
	}.run(t)
}

// TestAccServicehookJenkinsTriggerGenericBuild_planValidation covers the
// plan-time rejection of what the service would reject.
func TestAccServicehookJenkinsTriggerGenericBuild_planValidation(t *testing.T) {
	config := func(event, params string) string {
		return fmt.Sprintf(`
resource "betterado_servicehook_jenkins_trigger_generic_build" "test" {
  publisher_id    = "tfs"
  event_type      = %q
  server_base_url = "https://jenkins.example.com"
  username        = "ci"
  password        = "pw"
  build_name      = "build"
  build_params    = %q
}
`, event, params)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("workitem.created", "a:b"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)event_type`)},
			{Config: config("git.push", "no-colon"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)name:value`)},
		},
	})
}
