//go:build (all || data_workitemtrackingprocess_process_fields) && !exclude_data_workitemtrackingprocess_process_fields

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessProcessFields_DataSource_List(t *testing.T) {
	tfNode := "data.betterado_workitemtrackingprocess_process_fields.all"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceProcessFields(agileSystemProcessTypeId),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", agileSystemProcessTypeId),
					resource.TestCheckResourceAttr(tfNode, "process_id", agileSystemProcessTypeId),
					resource.TestCheckResourceAttrSet(tfNode, "fields.#"),
					processFieldsCheckEntry(tfNode, "System.Title", map[string]string{
						"name":        "Title",
						"type":        "string",
						"is_identity": "false",
						"is_locked":   "false",
					}),
					// An identity field reports is_identity.
					processFieldsCheckEntry(tfNode, "System.AssignedTo", map[string]string{
						"name":        "Assigned To",
						"is_identity": "true",
					}),
				),
			},
			{
				Config:             hclDataSourceProcessFields(agileSystemProcessTypeId),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessProcessFields_DataSource_UnknownProcess(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataSourceProcessFields(uuid.NewString()),
				ExpectError: processFieldsNotFoundRegexp,
			},
		},
	})
}

// processFieldsNotFoundRegexp matches the "Not found" diagnostic of the data source.
var processFieldsNotFoundRegexp = regexp.MustCompile(`Not found`)

func hclDataSourceProcessFields(processID string) string {
	return fmt.Sprintf(`
data "betterado_workitemtrackingprocess_process_fields" "all" {
  process_id = "%s"
}
`, processID)
}

// processFieldsCheckEntry finds the fields[*] entry with the reference name and
// asserts the given attributes of that entry.
func processFieldsCheckEntry(tfNode, referenceName string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		attrs := rs.Primary.Attributes
		for key, value := range attrs {
			if !strings.HasPrefix(key, "fields.") || !strings.HasSuffix(key, ".reference_name") || value != referenceName {
				continue
			}
			prefix := strings.TrimSuffix(key, "reference_name")
			for attribute, expected := range want {
				if got := attrs[prefix+attribute]; got != expected {
					return fmt.Errorf("%s%s = %q, want %q", prefix, attribute, got, expected)
				}
			}
			return nil
		}
		return fmt.Errorf("field %s not listed in %s", referenceName, tfNode)
	}
}
