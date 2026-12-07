//go:build (all || data_taskboard_columns) && !exclude_data_taskboard_columns

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const taskboardColumnsAccDataNode = "data.betterado_taskboard_columns.test"

// TestAccTaskboardColumns_dataSource reads the taskboard columns of the shared
// project's default team and compares every attribute with what the service
// holds. It writes nothing, so it holds whatever the team has: the process
// defaults (no columns) or columns an earlier test customized.
func TestAccTaskboardColumns_dataSource(t *testing.T) {
	config := taskboardColumnsAccDefaultTeam() + `
data "betterado_taskboard_columns" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(taskboardColumnsAccDataNode, "id"),
					resource.TestCheckResourceAttrPair(taskboardColumnsAccDataNode, "team_id", "data.betterado_team.default", "id"),
					resource.TestCheckResourceAttrSet(taskboardColumnsAccDataNode, "is_customized"),
					resource.TestCheckResourceAttrSet(taskboardColumnsAccDataNode, "is_valid"),
					taskboardColumnsAccDataMatchesLive(taskboardColumnsAccDataNode),
				),
			},
		},
	})
}

// taskboardColumnsAccDataMatchesLive compares the data source's attributes with a direct read.
func taskboardColumnsAccDataMatchesLive(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := taskboardColumnsAccLive(s, node)
		if err != nil {
			return err
		}
		if got == nil {
			return fmt.Errorf("the service returned no taskboard columns")
		}
		attrs := s.RootModule().Resources[node].Primary.Attributes
		_ = testutils.CaptureLiveEvidence("acceptance-data-taskboard-columns", fmt.Sprintf("%s/%s/%s/_apis/work/taskboardcolumns?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["team_id"]), got)
		count := 0
		if got.Columns != nil {
			count = len(*got.Columns)
		}
		if attrs["columns.#"] != strconv.Itoa(count) {
			return fmt.Errorf("columns.# = %s, the service holds %d columns", attrs["columns.#"], count)
		}
		for i := 0; i < count; i++ {
			c := (*got.Columns)[i]
			prefix := fmt.Sprintf("columns.%d.", i)
			if c.Id == nil || attrs[prefix+"id"] != c.Id.String() {
				return fmt.Errorf("%sid = %s, the service holds %v", prefix, attrs[prefix+"id"], c.Id)
			}
			if c.Name == nil || attrs[prefix+"name"] != *c.Name {
				return fmt.Errorf("%sname = %s, the service holds %v", prefix, attrs[prefix+"name"], c.Name)
			}
			if c.Order == nil || attrs[prefix+"order"] != strconv.Itoa(*c.Order) {
				return fmt.Errorf("%sorder = %s, the service holds %v", prefix, attrs[prefix+"order"], c.Order)
			}
			mapped := 0
			if c.Mappings != nil {
				mapped = len(*c.Mappings)
			}
			if attrs[prefix+"mappings.#"] != strconv.Itoa(mapped) {
				return fmt.Errorf("%smappings.# = %s, the service holds %d", prefix, attrs[prefix+"mappings.#"], mapped)
			}
		}
		if got.IsCustomized != nil && attrs["is_customized"] != strconv.FormatBool(*got.IsCustomized) {
			return fmt.Errorf("is_customized = %s, the service holds %v", attrs["is_customized"], *got.IsCustomized)
		}
		if got.IsValid != nil && attrs["is_valid"] != strconv.FormatBool(*got.IsValid) {
			return fmt.Errorf("is_valid = %s, the service holds %v", attrs["is_valid"], *got.IsValid)
		}
		return nil
	}
}
