//go:build (all || resource_servicehook_workplace_messaging_apps_http_request) && !exclude_resource_servicehook_workplace_messaging_apps_http_request

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const workplaceMessagingAppsHTTPRequestType = "betterado_servicehook_workplace_messaging_apps_http_request"

func workplaceMessagingAppsHTTPRequestConfig(projectID, url, user, password, headers, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_workplace_messaging_apps_http_request" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[7]s

  publisher_inputs = {
    projectId = %[1]q
  }

  url                    = %[2]q
  basic_auth_username    = %[3]q
  basic_auth_password    = %[4]q
  http_headers           = %[5]q
  business_justification = %[6]q
}
`, projectID, url, user, password, headers, justification, statusLine)
}

// TestAccServicehookWorkplaceMessagingAppsHttpRequest_basic covers create,
// read-back from the service, idempotency, an in-place update including the
// secret password, import and destroy (servicehook-142). The service stores the
// subscription without sending a request, so placeholder values run live.
func TestAccServicehookWorkplaceMessagingAppsHttpRequest_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := workplaceMessagingAppsHTTPRequestType + ".test"
	urlA := "https://a-" + name + ".example.com/hook"
	urlB := "https://b-" + name + ".example.com/hook"
	headersA := "X-Trace: " + name
	headersB := "X-Trace: " + name + "\nX-Other: second"

	servicehookConsumerActionTest{
		resourceType: workplaceMessagingAppsHTTPRequestType,
		node:         node,
		consumer:     "workplaceMessagingApps",
		action:       "httpRequest",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-workplace-messaging-apps-http-request",
		configA:      workplaceMessagingAppsHTTPRequestConfig(projectID, urlA, "user-a", "pass-a-"+name, headersA, "first "+name, ""),
		configB:      workplaceMessagingAppsHTTPRequestConfig(projectID, urlB, "user-b", "pass-b-"+name, headersB, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "url", urlA),
			resource.TestCheckResourceAttr(node, "basic_auth_username", "user-a"),
			resource.TestCheckResourceAttr(node, "basic_auth_password", "pass-a-"+name),
			resource.TestCheckResourceAttr(node, "http_headers", headersA),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "url", urlB),
			resource.TestCheckResourceAttr(node, "basic_auth_username", "user-b"),
			resource.TestCheckResourceAttr(node, "basic_auth_password", "pass-b-"+name),
			resource.TestCheckResourceAttr(node, "http_headers", headersB),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"url": urlA, "basicAuthUsername": "user-a", "httpHeaders": headersA, "businessJustification": "first " + name},
		serviceB:     map[string]string{"url": urlB, "basicAuthUsername": "user-b", "httpHeaders": headersB, "businessJustification": "second " + name},
		importKeys:   []string{"url", "basic_auth_username", "http_headers"},
		importIgnore: []string{"basic_auth_password"},
	}.run(t)
}

// TestAccServicehookWorkplaceMessagingAppsHttpRequest_planValidation covers the
// plan-time rejection of a URL without a scheme, of a header without a colon
// and of a username with a space.
func TestAccServicehookWorkplaceMessagingAppsHttpRequest_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_workplace_messaging_apps_http_request" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  url          = "example.com/hook"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)url.*absolute http or https URL`),
			},
			{
				Config: `
resource "betterado_servicehook_workplace_messaging_apps_http_request" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  url          = "https://example.com/hook"
  http_headers = "X-Trace"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)http_headers.*name:value`),
			},
			{
				Config: `
resource "betterado_servicehook_workplace_messaging_apps_http_request" "test" {
  publisher_id        = "tfs"
  event_type          = "git.push"
  url                 = "https://example.com/hook"
  basic_auth_username = "a b"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)whitespace`),
			},
		},
	})
}
