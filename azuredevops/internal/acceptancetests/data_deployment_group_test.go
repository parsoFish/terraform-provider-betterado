//go:build (all || data_deployment_group) && !exclude_data_deployment_group

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// deploymentGroupDataSourceAttributes are the attributes the data source and the resource
// must report identically.
var deploymentGroupDataSourceAttributes = []string{
	"name", "description", "pool_id", "machine_count", "machine_tags.#", "project_name", "pool_name",
	"pool_is_hosted", "pool_is_legacy", "pool_type", "pool_options", "pool_scope", "pool_size",
}

// TestAccDeploymentGroupDataSource_byName creates a deployment group and reads it back by
// name, comparing every attribute with the resource.
func TestAccDeploymentGroupDataSource_byName(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_deployment_group.test"
	resNode := "betterado_deployment_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil); deploymentGroupDataRequireClassic(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDeploymentGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclDeploymentGroupDataSource(name, "name"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", resNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "deployment_group_id", resNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "project_name", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "deployment"),
					resource.TestCheckResourceAttr(tfNode, "machine_tags.#", "0"),
					checkDeploymentGroupDataSourceMatchesResource(tfNode, resNode),
					captureDeploymentGroupDataSourceEvidence(tfNode),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclDeploymentGroupDataSource(name, "name"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDeploymentGroupDataSource_byID reads the group back by its id.
func TestAccDeploymentGroupDataSource_byID(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_deployment_group.test"
	resNode := "betterado_deployment_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil); deploymentGroupDataRequireClassic(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDeploymentGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclDeploymentGroupDataSource(name, "deployment_group_id"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", resNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					checkDeploymentGroupDataSourceMatchesResource(tfNode, resNode),
				),
			},
			{
				Config:             hclDeploymentGroupDataSource(name, "deployment_group_id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDeploymentGroupDataSource_notFound: a lookup that matches nothing is an error, and
// naming both keys (or neither) is rejected at plan time. Nothing is created.
func TestAccDeploymentGroupDataSource_notFound(t *testing.T) {
	missing := testutils.GenerateResourceName()
	lookup := func(keys string) string {
		return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_deployment_group" "test" {
  project_id = data.betterado_project.fixture.id
  %[2]s
}
`, SharedFixtureProjectName, keys)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      lookup(fmt.Sprintf("name = %q", missing)),
				ExpectError: regexp.MustCompile(`Unable to find deployment group with name`),
			},
			{
				Config:      lookup("deployment_group_id = 2147483000"),
				ExpectError: regexp.MustCompile(`Unable to find deployment group with id`),
			},
			{
				Config:      lookup(fmt.Sprintf("name = %q\n  deployment_group_id = 1", missing)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
			},
			{
				Config:      lookup(""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Exactly one of these attributes must be configured`),
			},
		},
	})
}

// deploymentGroupDataRequireClassic skips the test when the organisation blocks classic
// deployment groups. It only creates and deletes a canary group; it changes no setting.
func deploymentGroupDataRequireClassic(t *testing.T) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building direct client: %v", err)
	}
	skipUnlessClassicDeploymentGroupsAllowed(t, clients)
}

// checkDeploymentGroupDataSourceMatchesResource compares every shared attribute.
func checkDeploymentGroupDataSourceMatchesResource(dataNode, resNode string) resource.TestCheckFunc {
	checks := make([]resource.TestCheckFunc, 0, len(deploymentGroupDataSourceAttributes))
	for _, attribute := range deploymentGroupDataSourceAttributes {
		checks = append(checks, resource.TestCheckResourceAttrPair(dataNode, attribute, resNode, attribute))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// captureDeploymentGroupDataSourceEvidence records the live API response for the data source.
// Best-effort: a capture failure never fails the test.
func captureDeploymentGroupDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		dgID, parseErr := strconv.Atoi(res.Primary.ID)
		if parseErr != nil {
			return nil //nolint:nilerr // best-effort: parse failure must not fail the test
		}
		clients, clientErr := testutils.GetDirectClient()
		if clientErr != nil {
			return nil //nolint:nilerr // best-effort: client failure must not fail the test
		}
		dg, readErr := readDeploymentGroup(clients, projectID, dgID)
		if readErr != nil || dg == nil {
			return nil //nolint:nilerr // best-effort: API failure must not fail the test
		}
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/deploymentgroups/%d?$expand=tags&api-version=7.1-preview.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, dgID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-deployment-group", url, dg)
		return nil
	}
}

// hclDeploymentGroupDataSource creates a deployment group in the standing fixture project and
// reads it with the data source, by the given key ("name" or "deployment_group_id").
func hclDeploymentGroupDataSource(name, key string) string {
	lookup := "name       = betterado_deployment_group.test.name"
	if key == "deployment_group_id" {
		lookup = "deployment_group_id = betterado_deployment_group.test.id"
	}
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_deployment_group" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

data "betterado_deployment_group" "test" {
  project_id = betterado_deployment_group.test.project_id
  %[3]s
}
`, name, SharedFixtureProjectName, lookup)
}
