//go:build (all || data_iteration_capacities) && !exclude_data_iteration_capacities

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// iterationCapacitiesAccLive reads the capacity roll-up straight from the API for the
// project_id and iteration_id the data source holds in state.
func iterationCapacitiesAccLive(s *terraform.State, tfNode string) (*work.IterationCapacity, string, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("data source %s not found in state", tfNode)
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building the client: %w", err)
	}
	projectID, iterationID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["iteration_id"]
	id, err := uuid.Parse(iterationID)
	if err != nil {
		return nil, "", fmt.Errorf("iteration_id %q: %w", iterationID, err)
	}
	got, err := clients.WorkClient.GetTotalIterationCapacities(context.Background(), work.GetTotalIterationCapacitiesArgs{
		Project:     converter.String(projectID),
		IterationId: &id,
	})
	if err != nil {
		return nil, "", fmt.Errorf("reading the capacities of iteration %s: %w", iterationID, err)
	}
	url := fmt.Sprintf("%s/%s/_apis/work/iterations/%s/iterationcapacities?api-version=7.1-preview.1",
		strings.TrimSuffix(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, iterationID)
	return got, url, nil
}

// iterationCapacitiesAccCompare asserts every attribute of the data source equals the live
// roll-up: the totals, and each team's share by team id.
func iterationCapacitiesAccCompare(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs := s.RootModule().Resources[tfNode]
		if rs == nil {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		got, url, err := iterationCapacitiesAccLive(s, tfNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-iteration-capacities", url, got)

		attrs := rs.Primary.Attributes
		if got.TotalIterationCapacityPerDay == nil || attrs["total_iteration_capacity_per_day"] != strconv.FormatFloat(*got.TotalIterationCapacityPerDay, 'f', -1, 64) {
			return fmt.Errorf("live total capacity per day = %v, data source = %q", got.TotalIterationCapacityPerDay, attrs["total_iteration_capacity_per_day"])
		}
		if got.TotalIterationDaysOff == nil || attrs["total_iteration_days_off"] != strconv.Itoa(*got.TotalIterationDaysOff) {
			return fmt.Errorf("live total days off = %v, data source = %q", got.TotalIterationDaysOff, attrs["total_iteration_days_off"])
		}
		var live []work.TeamCapacityTotals
		if got.Teams != nil {
			live = append(live, *got.Teams...)
		}
		if attrs["teams.#"] != strconv.Itoa(len(live)) {
			return fmt.Errorf("live teams = %d, data source teams.# = %q", len(live), attrs["teams.#"])
		}
		sort.Slice(live, func(i, j int) bool { return live[i].TeamId.String() < live[j].TeamId.String() })
		for i, team := range live {
			prefix := fmt.Sprintf("teams.%d.", i)
			if team.TeamId == nil || attrs[prefix+"team_id"] != team.TeamId.String() {
				return fmt.Errorf("live team %d id = %v, data source = %q", i, team.TeamId, attrs[prefix+"team_id"])
			}
			if team.TeamCapacityPerDay == nil || attrs[prefix+"team_capacity_per_day"] != strconv.FormatFloat(*team.TeamCapacityPerDay, 'f', -1, 64) {
				return fmt.Errorf("live team %d capacity per day = %v, data source = %q", i, team.TeamCapacityPerDay, attrs[prefix+"team_capacity_per_day"])
			}
			if team.TeamTotalDaysOff == nil || attrs[prefix+"team_total_days_off"] != strconv.Itoa(*team.TeamTotalDaysOff) {
				return fmt.Errorf("live team %d days off = %v, data source = %q", i, team.TeamTotalDaysOff, attrs[prefix+"team_total_days_off"])
			}
		}
		return nil
	}
}

// TestAccIterationCapacitiesDataSource_usedByATeam reads the first iteration of the shared
// fixture project, which the project's default team uses, and compares the roll-up and the
// team's share with the service.
func TestAccIterationCapacitiesDataSource_usedByATeam(t *testing.T) {
	tf := "data.betterado_iteration_capacities.test"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_iteration" "first" {
  project_id     = data.betterado_project.project.id
  path           = "/Iteration 1"
  fetch_children = false
}

data "betterado_iteration_capacities" "test" {
  project_id   = data.betterado_project.project.id
  iteration_id = data.betterado_iteration.first.id
}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "data.betterado_iteration.first", "id"),
					resource.TestCheckResourceAttrSet(tf, "total_iteration_capacity_per_day"),
					resource.TestCheckResourceAttrSet(tf, "total_iteration_days_off"),
					resource.TestCheckResourceAttr(tf, "teams.#", "1"),
					resource.TestCheckResourceAttrSet(tf, "teams.0.team_id"),
					resource.TestCheckResourceAttrSet(tf, "teams.0.team_capacity_per_day"),
					resource.TestCheckResourceAttrSet(tf, "teams.0.team_total_days_off"),
					iterationCapacitiesAccCompare(tf),
				),
			},
			{
				// The same configuration plans no change.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIterationCapacitiesDataSource_unusedIteration reads an iteration no team uses: the
// teams list is empty, not unset, and the totals are the service's.
func TestAccIterationCapacitiesDataSource_unusedIteration(t *testing.T) {
	tf := "data.betterado_iteration_capacities.test"
	name := testutils.GenerateResourceName()
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_iteration" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

data "betterado_iteration_capacities" "test" {
  project_id   = data.betterado_project.project.id
  iteration_id = betterado_iteration.test.id
}
`, SharedFixtureProjectName, name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             iterationCapacitiesAccCheckIterationGone,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "betterado_iteration.test", "id"),
					resource.TestCheckResourceAttr(tf, "teams.#", "0"),
					resource.TestCheckResourceAttrSet(tf, "total_iteration_capacity_per_day"),
					resource.TestCheckResourceAttrSet(tf, "total_iteration_days_off"),
					iterationCapacitiesAccCompare(tf),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// iterationCapacitiesAccCheckIterationGone asserts the iteration the test created is gone.
func iterationCapacitiesAccCheckIterationGone(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	structure := workitemtracking.TreeStructureGroupValues.Iterations
	for address, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_iteration" || strings.HasPrefix(address, "data.") {
			continue
		}
		projectID := rs.Primary.Attributes["project_id"]
		apiPath := strings.Trim(rs.Primary.Attributes["full_path"], "/")
		err := testutils.EventuallyGone(func() error {
			got, getErr := clients.WorkItemTrackingClient.GetClassificationNode(context.Background(), workitemtracking.GetClassificationNodeArgs{
				Project:        &projectID,
				StructureGroup: &structure,
				Path:           &apiPath,
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("checking iteration %q: %w", apiPath, getErr)
			}
			if got == nil || got.Identifier == nil {
				return nil
			}
			return fmt.Errorf("iteration %q in project %s still exists", apiPath, projectID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
