//go:build (all || data_deployment_groups) && !exclude_data_deployment_groups

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccDeploymentGroupsDataSource_filters sends every filter to the live
// service. It needs no deployment group, so it runs in an organisation that
// disables classic pipelines: the service answers every filtered list with an
// empty page.
func TestAccDeploymentGroupsDataSource_filters(t *testing.T) {
	missingName := testutils.GenerateResourceName()
	tfNode := "data.betterado_deployment_groups.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDeploymentGroupsDataFilters(missingName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttr(tfNode, "name", missingName),
					resource.TestCheckResourceAttr(tfNode, "action_filter", "manage"),
					resource.TestCheckResourceAttr(tfNode, "expand", "tags"),
					resource.TestCheckResourceAttr(tfNode, "ids.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "ids.*", "2147483000"),
					resource.TestCheckResourceAttr(tfNode, "deployment_groups.#", "0"),
					captureDeploymentGroupsDataEvidence(),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclDeploymentGroupsDataFilters(missingName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDeploymentGroupsDataSource_lists lists real deployment groups through
// every filter. It skips where the organisation disables classic deployment
// pipelines, because no deployment group can then be created.
func TestAccDeploymentGroupsDataSource_lists(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_deployment_groups.by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			deploymentGroupsDataRequireClassicPipelines(t)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDeploymentGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclDeploymentGroupsDataLists(name),
				Check: resource.ComposeTestCheckFunc(
					// name filter: exactly the one group.
					resource.TestCheckResourceAttr(tfNode, "deployment_groups.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "deployment_groups.0.name", name),
					resource.TestCheckResourceAttr(tfNode, "deployment_groups.0.description", "listed by terraform"),
					resource.TestCheckResourceAttrPair(tfNode, "deployment_groups.0.pool_id", "betterado_deployment_group.one", "pool_id"),
					resource.TestCheckResourceAttr(tfNode, "deployment_groups.0.machine_count", "0"),
					resource.TestCheckResourceAttr(tfNode, "deployment_groups.0.machine_tags.#", "0"),
					// ids filter: only the second group.
					resource.TestCheckResourceAttr("data.betterado_deployment_groups.by_ids", "deployment_groups.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_deployment_groups.by_ids", "deployment_groups.0.name", name+"-two"),
					// action_filter alone: both groups are listed (others may exist in the shared project).
					testutils.CheckNestedKeyExistsWithValue("data.betterado_deployment_groups.all", "name", name),
					testutils.CheckNestedKeyExistsWithValue("data.betterado_deployment_groups.all", "name", name+"-two"),
				),
			},
			{
				Config:             hclDeploymentGroupsDataLists(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// deploymentGroupsDataRequireClassicPipelines skips the test when the
// organisation does not let a deployment group be created. It only probes: it
// changes no setting and removes the probe group again.
func deploymentGroupsDataRequireClassicPipelines(t *testing.T) {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building direct client: %v", err)
	}
	ctx := context.Background()
	probeName := testutils.GenerateResourceName()
	probe, err := clients.TaskAgentClient.AddDeploymentGroup(ctx, taskagent.AddDeploymentGroupArgs{
		Project:         converter.String(SharedFixtureProjectName),
		DeploymentGroup: &taskagent.DeploymentGroupCreateParameter{Name: &probeName},
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "classic pipelines are disabled") {
			t.Skip("org policy blocks classic deployment pipeline creation: no deployment group can be created")
		}
		t.Fatalf("probing deployment group creation: %v", err)
	}
	if probe != nil && probe.Id != nil {
		if err := clients.TaskAgentClient.DeleteDeploymentGroup(ctx, taskagent.DeleteDeploymentGroupArgs{
			Project:           converter.String(SharedFixtureProjectName),
			DeploymentGroupId: probe.Id,
		}); err != nil {
			t.Fatalf("deleting probe deployment group %d: %v", *probe.Id, err)
		}
	}
}

// captureDeploymentGroupsDataEvidence records the live list the data source reads.
func captureDeploymentGroupsDataEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["data.betterado_deployment_groups.test"]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		page, err := clients.TaskAgentClient.GetDeploymentGroups(context.Background(), taskagent.GetDeploymentGroupsArgs{Project: &projectID})
		if err != nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/deploymentgroups?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-deployment-groups", url, page)
		return nil
	}
}

func hclDeploymentGroupsDataFilters(missingName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

data "betterado_deployment_groups" "test" {
  project_id    = data.betterado_project.fixture.id
  name          = %[1]q
  ids           = [2147483000, 2147483001]
  action_filter = "manage"
  expand        = "tags"
}
`, missingName, SharedFixtureProjectName)
}

func hclDeploymentGroupsDataLists(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_deployment_group" "one" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = "listed by terraform"
}

resource "betterado_deployment_group" "two" {
  project_id = data.betterado_project.fixture.id
  name       = "%[1]s-two"
}

data "betterado_deployment_groups" "by_name" {
  project_id = data.betterado_project.fixture.id
  name       = betterado_deployment_group.one.name
  expand     = "tags"
}

data "betterado_deployment_groups" "by_ids" {
  project_id = data.betterado_project.fixture.id
  ids        = [tonumber(betterado_deployment_group.two.id)]
}

data "betterado_deployment_groups" "all" {
  project_id    = data.betterado_project.fixture.id
  action_filter = "use"
  depends_on    = [betterado_deployment_group.one, betterado_deployment_group.two]
}
`, name, SharedFixtureProjectName)
}
