//go:build (all || resource_servicehook_grafana_add_annotation) && !exclude_resource_servicehook_grafana_add_annotation

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	grafanaAddAnnotationType = "betterado_servicehook_grafana_add_annotation"
	grafanaEventType         = "ms.vss-release.deployment-completed-event"
)

func grafanaAddAnnotationConfig(projectID, url, token, tags string, window bool, text, dashboard, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_grafana_add_annotation" "test" {
  publisher_id = "rm"
  event_type   = %[9]q
  %[8]s

  publisher_inputs = {
    projectId = %[1]q
  }

  url                                   = %[2]q
  api_token                             = %[3]q
  tags                                  = %[4]q
  annotation_deployment_duration_window = %[5]t
  text                                  = %[6]q
  dashboard_id                          = %[7]q
}
`, projectID, url, token, tags, window, text, dashboard, statusLine, grafanaEventType)
}

// TestAccServicehookGrafanaAddAnnotation_basic covers create, read-back from
// the service, idempotency, an in-place update of every input and of the
// status, import, and destroy (servicehook-126). The service stores the
// subscription without calling Grafana, so a placeholder URL and token do.
func TestAccServicehookGrafanaAddAnnotation_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := grafanaAddAnnotationType + ".test"

	servicehookConsumerActionTest{
		resourceType: grafanaAddAnnotationType,
		node:         node,
		consumer:     "grafana",
		action:       "addAnnotation",
		eventType:    grafanaEventType,
		evidence:     "acceptance-resource-servicehook-grafana-add-annotation",
		configA:      grafanaAddAnnotationConfig(projectID, "https://"+name+".example.com", "token-a", "release,"+name, true, "first "+name, "dash-a", ""),
		configB:      grafanaAddAnnotationConfig(projectID, "https://"+name+"-b.example.com", "token-b", "deploy,"+name, false, "second "+name, "dash-b", "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_id", "rm"),
			resource.TestCheckResourceAttr(node, "url", "https://"+name+".example.com"),
			resource.TestCheckResourceAttr(node, "api_token", "token-a"),
			resource.TestCheckResourceAttr(node, "tags", "release,"+name),
			resource.TestCheckResourceAttr(node, "annotation_deployment_duration_window", "true"),
			resource.TestCheckResourceAttr(node, "text", "first "+name),
			resource.TestCheckResourceAttr(node, "dashboard_id", "dash-a"),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "url", "https://"+name+"-b.example.com"),
			resource.TestCheckResourceAttr(node, "api_token", "token-b"),
			resource.TestCheckResourceAttr(node, "tags", "deploy,"+name),
			resource.TestCheckResourceAttr(node, "annotation_deployment_duration_window", "false"),
			resource.TestCheckResourceAttr(node, "text", "second "+name),
			resource.TestCheckResourceAttr(node, "dashboard_id", "dash-b"),
		},
		serviceA:     map[string]string{"url": "https://" + name + ".example.com", "tags": "release," + name, "text": "first " + name, "dashboardId": "dash-a"},
		serviceB:     map[string]string{"url": "https://" + name + "-b.example.com", "tags": "deploy," + name, "text": "second " + name, "dashboardId": "dash-b"},
		importKeys:   []string{"url", "tags"},
		importIgnore: []string{"api_token"},
	}.run(t)
}

// TestAccServicehookGrafanaAddAnnotation_planValidation covers the plan-time
// rejection of an event the action does not support and of a URL without a scheme.
func TestAccServicehookGrafanaAddAnnotation_planValidation(t *testing.T) {
	config := func(event, url string) string {
		return fmt.Sprintf(`
resource "betterado_servicehook_grafana_add_annotation" "test" {
  publisher_id = "rm"
  event_type   = %q
  url          = %q
  api_token    = "token"
  tags         = "release"
}
`, event, url)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("ms.vss-release.release-created-event", "https://grafana.example.com"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)event_type`)},
			{Config: config(grafanaEventType, "grafana.example.com"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)absolute http or https URL`)},
		},
	})
}
