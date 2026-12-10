//go:build (all || data_membership_state) && !exclude_data_membership_state

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccMembershipStateDataSource_group reads the state of a group created for
// the test; a live group is active.
func TestAccMembershipStateDataSource_group(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tfNode := "data.betterado_membership_state.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclMembershipState(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "descriptor", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttr(tfNode, "active", "true"),
					checkMembershipStateReadBack(tfNode),
				),
			},
			{
				Config:             hclMembershipState(groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclMembershipState(groupName string) string {
	return hclGroupSharedProject() + fmt.Sprintf(`
resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %q
}

data "betterado_membership_state" "test" {
  descriptor = betterado_group.test.descriptor
}
`, groupName)
}

// checkMembershipStateReadBack asks the service for the state and compares it
// with the data source.
func checkMembershipStateReadBack(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		descriptor := res.Primary.Attributes["descriptor"]
		got, err := clients.GraphClient.GetMembershipState(context.Background(), graph.GetMembershipStateArgs{SubjectDescriptor: &descriptor})
		if err != nil || got == nil || got.Active == nil {
			return fmt.Errorf("reading the membership state of %s: %v", descriptor, err)
		}
		if strconv.FormatBool(*got.Active) != res.Primary.Attributes["active"] {
			return fmt.Errorf("active in state is %q, the service says %t", res.Primary.Attributes["active"], *got.Active)
		}
		url := fmt.Sprintf("%s/_apis/graph/membershipstates/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), descriptor)
		_ = testutils.CaptureLiveEvidence("acceptance-data-membership-state", url, got)
		return nil
	}
}
