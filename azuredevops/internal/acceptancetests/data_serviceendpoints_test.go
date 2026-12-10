//go:build (all || data_serviceendpoints) && !exclude_data_serviceendpoints

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpoints_dataSource covers the betterado_serviceendpoints
// list data source in the shared fixture project: two generic endpoints are
// created, then listed through each filter. The endpoints are named so the
// name ordering of the list is known. The update step changes a description
// and the list follows; two rejected filter combinations come first.
func TestAccServiceEndpoints_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	nameA, nameB := name+"-a", name+"-b"

	epA := "betterado_serviceendpoint_generic.a"
	epB := "betterado_serviceendpoint_generic.b"
	all := "data.betterado_serviceendpoints.all"

	first := hclServiceEndpointsList(nameA, nameB, "first a", "first b")
	updated := hclServiceEndpointsList(nameA, nameB, "second a", "first b")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually("betterado_serviceendpoint_generic"),
		Steps: []resource.TestStep{
			// Rejected configurations come first: the post-test destroy runs
			// with the last config, which must be a valid one.
			{
				Config:      hclServiceEndpointsListBadFilter(`action_filter = "admin"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)action_filter.*must be one of`),
			},
			{
				Config:      hclServiceEndpointsListBadFilter("type = \"generic\"\n  owner = \"library\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)type.*owner|owner.*type`),
			},
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(all, "endpoints.#", "2"),
					resource.TestCheckResourceAttrPair(all, "endpoints.0.id", epA, "id"),
					resource.TestCheckResourceAttr(all, "endpoints.0.name", nameA),
					resource.TestCheckResourceAttr(all, "endpoints.0.type", "generic"),
					resource.TestCheckResourceAttr(all, "endpoints.0.url", "https://list-a.example.com"),
					resource.TestCheckResourceAttr(all, "endpoints.0.owner", "Library"),
					resource.TestCheckResourceAttr(all, "endpoints.0.is_ready", "true"),
					resource.TestCheckResourceAttr(all, "endpoints.0.is_shared", "false"),
					resource.TestCheckResourceAttr(all, "endpoints.0.description", "first a"),
					resource.TestCheckResourceAttrPair(all, "endpoints.1.id", epB, "id"),
					resource.TestCheckResourceAttr(all, "endpoints.1.name", nameB),
					resource.TestCheckResourceAttr(all, "endpoints.1.url", "https://list-b.example.com"),
					resource.TestCheckResourceAttr(all, "endpoints.1.description", "first b"),

					// a single id narrows the list
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.one", "endpoints.#", "1"),
					resource.TestCheckResourceAttrPair("data.betterado_serviceendpoints.one", "endpoints.0.id", epB, "id"),

					// filters that match
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.by_owner", "endpoints.#", "2"),
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.by_type", "endpoints.#", "2"),
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.by_scheme", "endpoints.#", "2"),
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.by_action", "endpoints.#", "2"),
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.with_failed", "endpoints.#", "2"),

					// filters that exclude both
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.other_type", "endpoints.#", "0"),
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.other_scheme", "endpoints.#", "0"),
					resource.TestCheckResourceAttr("data.betterado_serviceendpoints.other_owner", "endpoints.#", "0"),

					captureServiceEndpointsListEvidence(epA),
				),
			},
			{
				// idempotency: re-plan must produce no diff
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(all, "endpoints.#", "2"),
					resource.TestCheckResourceAttr(all, "endpoints.0.description", "second a"),
					resource.TestCheckResourceAttr(all, "endpoints.1.description", "first b"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// captureServiceEndpointsListEvidence stores a live GET of the list route as
// evidence, filtered to the endpoint behind the node.
func captureServiceEndpointsListEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureServiceEndpointsListEvidence: build client: %w", err)
		}
		projectID := res.Primary.Attributes["project_id"]
		eps, err := clients.ServiceEndpointClient.GetServiceEndpoints(context.Background(),
			serviceendpoint.GetServiceEndpointsArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("listing service endpoints: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/serviceendpoint/endpoints?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-serviceendpoints", url, eps)
		return nil
	}
}

func hclServiceEndpointsList(nameA, nameB, descA, descB string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_serviceendpoint_generic" "a" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  server_url            = "https://list-a.example.com"
  username              = "list-user"
  password              = "not-a-real-password"
  description           = %[3]q
}

resource "betterado_serviceendpoint_generic" "b" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[2]q
  server_url            = "https://list-b.example.com"
  username              = "list-user"
  password              = "not-a-real-password"
  description           = %[4]q
}

data "betterado_serviceendpoints" "all" {
  project_id   = data.betterado_project.test.id
  endpoint_ids = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "one" {
  project_id   = data.betterado_project.test.name
  endpoint_ids = [betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "by_owner" {
  project_id   = data.betterado_project.test.id
  owner        = "library"
  endpoint_ids = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "by_scheme" {
  project_id   = data.betterado_project.test.id
  auth_schemes = ["UsernamePassword"]
  endpoint_ids = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "by_action" {
  project_id    = data.betterado_project.test.id
  action_filter = "manage"
  endpoint_ids  = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "with_failed" {
  project_id     = data.betterado_project.test.id
  include_failed = true
  endpoint_ids   = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "by_type" {
  project_id   = data.betterado_project.test.id
  type         = "generic"
  endpoint_ids = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "other_type" {
  project_id   = data.betterado_project.test.id
  type         = "azurerm"
  endpoint_ids = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "other_scheme" {
  project_id   = data.betterado_project.test.id
  auth_schemes = ["Token"]
  endpoint_ids = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}

data "betterado_serviceendpoints" "other_owner" {
  project_id   = data.betterado_project.test.id
  owner        = "agentcloud"
  endpoint_ids = [betterado_serviceendpoint_generic.a.id, betterado_serviceendpoint_generic.b.id]
}
`, nameA, nameB, descA, descB, SharedFixtureProjectName)
}

func hclServiceEndpointsListBadFilter(filter string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_serviceendpoints" "bad" {
  project_id = data.betterado_project.test.id
  %[2]s
}
`, SharedFixtureProjectName, filter)
}
