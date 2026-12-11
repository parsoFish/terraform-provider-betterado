//go:build (all || data_workitemtrackingprocess_process_field) && !exclude_data_workitemtrackingprocess_process_field

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessProcessField_DataSource_Get(t *testing.T) {
	tfNode := "data.betterado_workitemtrackingprocess_process_field.title"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceProcessField("System.Title"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", agileSystemProcessTypeId+"/System.Title"),
					resource.TestCheckResourceAttr(tfNode, "process_id", agileSystemProcessTypeId),
					resource.TestCheckResourceAttr(tfNode, "reference_name", "System.Title"),
					resource.TestCheckResourceAttr(tfNode, "name", "Title"),
					resource.TestCheckResourceAttr(tfNode, "type", "string"),
					resource.TestCheckResourceAttr(tfNode, "is_identity", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_locked", "false"),
					resource.TestMatchResourceAttr(tfNode, "url", processFieldURLRegexp("System.Title")),
				),
			},
			{
				Config:             hclDataSourceProcessField("System.Title"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// An identity field reports is_identity; the match on the reference name ignores case.
				Config: hclDataSourceProcessField("system.assignedto"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "reference_name", "system.assignedto"),
					resource.TestCheckResourceAttr(tfNode, "name", "Assigned To"),
					resource.TestCheckResourceAttr(tfNode, "is_identity", "true"),
				),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessProcessField_DataSource_UnknownField(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataSourceProcessField("Custom.DoesNotExist"),
				ExpectError: regexpNotFound,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessProcessField_DataSource_UnknownProcess(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_process_field" "title" {
  process_id     = "%s"
  reference_name = "System.Title"
}
`, uuid.NewString()),
				ExpectError: regexpNotFound,
			},
		},
	})
}

func hclDataSourceProcessField(referenceName string) string {
	return fmt.Sprintf(`
data "betterado_workitemtrackingprocess_process_field" "title" {
  process_id     = "%s"
  reference_name = "%s"
}
`, agileSystemProcessTypeId, referenceName)
}

func processFieldURLRegexp(referenceName string) *regexp.Regexp {
	return regexp.MustCompile(`/_apis/work/processes/` + agileSystemProcessTypeId + `/fields/` + strings.ReplaceAll(referenceName, ".", `\.`) + `$`)
}
