//go:build (all || data_tfvc_shelvesets) && !exclude_data_tfvc_shelvesets

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const tfvcShelvesetsAllNode = "data.betterado_tfvc_shelvesets.all"

// TestAccDataSourceTfvcShelvesets_basic lists the shelvesets of the organisation. The service offers no write for
// shelvesets, so the test compares the list with what the service itself lists (none, unless someone shelved
// changes in a TFVC client) and checks the attributes the data source sets in either case.
func TestAccDataSourceTfvcShelvesets_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTfvcShelvesets(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfvcShelvesetsAllNode, "id", "shelvesets"),
					resource.TestCheckResourceAttrSet(tfvcShelvesetsAllNode, "shelvesets.#"),
					resource.TestCheckResourceAttr("data.betterado_tfvc_shelvesets.nobody", "shelvesets.#", "0"),
					checkTfvcShelvesetsAgainstTheService(),
				),
			},
			{
				Config:             hclTfvcShelvesets(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkTfvcShelvesetsAgainstTheService reads the shelvesets straight from the API and compares them.
func checkTfvcShelvesetsAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		node, ok := s.RootModule().Resources[tfvcShelvesetsAllNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfvcShelvesetsAllNode)
		}
		attrs := node.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		shelvesets, err := clients.TfvcClient.GetShelvesets(clients.Ctx, tfvc.GetShelvesetsArgs{})
		if err != nil {
			return fmt.Errorf("reading the shelvesets: %w", err)
		}
		if shelvesets == nil || strconv.Itoa(len(*shelvesets)) != attrs["shelvesets.#"] {
			return fmt.Errorf("the service lists %v shelvesets, the data source %s", shelvesets, attrs["shelvesets.#"])
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/tfvc/shelvesets?api-version=7.1"
		_ = testutils.CaptureLiveEvidence("acceptance-data-tfvc_shelvesets", url, shelvesets)
		return nil
	}
}

func hclTfvcShelvesets() string {
	return `
data "betterado_tfvc_shelvesets" "all" {
  changes_per_shelveset = 5
  include_work_items    = true
}

# An owner nobody is: the filter narrows the list to nothing.
data "betterado_tfvc_shelvesets" "nobody" {
  owner = "00000000-0000-0000-0000-000000000000"
}
`
}
