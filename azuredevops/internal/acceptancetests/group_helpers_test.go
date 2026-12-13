// Shared by the group, graph subject and service principal tests: this file carries the union of their build
// tags, so a build without them (the lint in CI) does not see unused helpers.
//
//go:build all || data_descriptor || data_storage_key || data_graph_subject || data_graph_subjects || data_group || data_groups || data_membership_state || data_service_principals || resource_group || resource_service_principal

package acceptancetests

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Helpers shared by the betterado_group resource and data source acceptance
// tests, which carry different build tags.

func groupLiveClient() (*client.AggregatedClient, error) {
	return testutils.GetDirectClient()
}

// checkGroupDestroyed verifies every betterado_group in the state is gone: the
// service answers 404, or still returns the group flagged deleted for a while.
func checkGroupDestroyed(s *terraform.State) error {
	clients, err := groupLiveClient()
	if err != nil {
		return fmt.Errorf("checkGroupDestroyed: failed to build ADO client: %v", err)
	}
	for addr, res := range s.RootModule().Resources {
		// A betterado_group data source shares the type; only managed groups were created by the test.
		if res.Type != "betterado_group" || strings.HasPrefix(addr, "data.") {
			continue
		}
		id := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			g, err := clients.GraphClient.GetGroup(context.Background(), graph.GetGroupArgs{
				GroupDescriptor: converter.String(id),
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("looking up group %s: %v", id, err)
			}
			if g != nil && g.IsDeleted != nil && *g.IsDeleted {
				return nil
			}
			return fmt.Errorf("group %s is still served after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// hclGroupSharedProject looks up the persistent shared project: the groups under
// test are scoped to it and destroyed with the test.
func hclGroupSharedProject() string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %q
}
`, SharedFixtureProjectName)
}
