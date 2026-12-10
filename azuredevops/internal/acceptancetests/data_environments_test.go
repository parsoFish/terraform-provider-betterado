//go:build (all || data_environments) && !exclude_data_environments

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccEnvironments_dataSource lists the environments of the standing fixture project after
// the test created two, and narrows the list with the name filter.
func TestAccEnvironments_dataSource(t *testing.T) {
	nameA := testutils.GenerateResourceName()
	nameB := testutils.GenerateResourceName()
	dsAll := "data.betterado_environments.all"
	dsFiltered := "data.betterado_environments.filtered"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentsDataSource(nameA, nameB),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsAll, "id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttrPair(dsAll, "project_id", "data.betterado_project.fixture", "id"),
					taskagent23ListHasItem(dsAll, "environments", "id", "name", "betterado_environment.a", "name"),
					taskagent23ListHasItem(dsAll, "environments", "id", "name", "betterado_environment.b", "name"),
					taskagent23EnvironmentsItemDetails(dsAll, "betterado_environment.a"),
					taskagent23ListHasItem(dsFiltered, "environments", "id", "name", "betterado_environment.a", "name"),
					resource.TestCheckResourceAttr(dsFiltered, "name", nameA),
					taskagent23EnvironmentsFilterExcludes(dsFiltered, "betterado_environment.b"),
					taskagent23CaptureEvidence("acceptance-data-environments", "{project}/_apis/distributedtask/environments?api-version=7.1-preview.1",
						func(c *client.AggregatedClient) (interface{}, error) {
							project := SharedFixtureProjectName
							return c.TaskAgentClient.GetEnvironments(context.Background(), taskagent.GetEnvironmentsArgs{Project: &project, Top: converter.Int(10)})
						}),
				),
			},
			{
				Config:             hclEnvironmentsDataSource(nameA, nameB),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// taskagent23EnvironmentsItemDetails checks the attributes of the listed copy of an environment.
func taskagent23EnvironmentsItemDetails(dsNode, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		i, err := taskagent23FindListItem(s, dsNode, "environments", "id", "name", tfNode, "name")
		if err != nil {
			return err
		}
		prefix := fmt.Sprintf("environments.%d.", i)
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair(dsNode, prefix+"description", tfNode, "description"),
			resource.TestCheckResourceAttrPair(dsNode, prefix+"created_by", tfNode, "created_by"),
			resource.TestCheckResourceAttrPair(dsNode, prefix+"created_on", tfNode, "created_on"),
			resource.TestCheckResourceAttrSet(dsNode, prefix+"last_modified_by"),
			resource.TestCheckResourceAttrSet(dsNode, prefix+"last_modified_on"),
		)(s)
	}
}

// taskagent23EnvironmentsFilterExcludes checks that a differently named environment is not listed.
func taskagent23EnvironmentsFilterExcludes(dsNode, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if _, err := taskagent23FindListItem(s, dsNode, "environments", "id", "name", tfNode, "name"); err == nil {
			return fmt.Errorf("%s lists %s although the name filter does not match it", dsNode, tfNode)
		}
		return nil
	}
}

func hclEnvironmentsDataSource(nameA, nameB string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_environment" "a" {
  project_id  = data.betterado_project.fixture.id
  name        = %[1]q
  description = "Managed by Terraform"
}

resource "betterado_environment" "b" {
  project_id = data.betterado_project.fixture.id
  name       = %[2]q
}

data "betterado_environments" "all" {
  project_id = data.betterado_project.fixture.id
  depends_on = [betterado_environment.a, betterado_environment.b]
}

data "betterado_environments" "filtered" {
  project_id = data.betterado_project.fixture.id
  name       = betterado_environment.a.name
}
`, nameA, nameB, SharedFixtureProjectName)
}
