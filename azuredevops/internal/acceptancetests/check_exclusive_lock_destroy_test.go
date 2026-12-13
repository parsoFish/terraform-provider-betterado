//go:build (all || resource_check_exclusive_lock || data_check_exclusive_lock) && !(exclude_resource_check_exclusive_lock && exclude_data_check_exclusive_lock)

package acceptancetests

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// checkExclusiveLockDestroyed asks the service for every exclusive lock check in the state and passes once each is gone.
// The service can serve a deleted check for a few seconds, so the lookup is retried; only a 404 counts as gone.
func checkExclusiveLockDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		clients, err := testutils.GetADOClientsFromEnv()
		if err != nil {
			return err
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_check_exclusive_lock" {
				continue
			}
			var id int
			if _, err := fmt.Sscanf(res.Primary.ID, "%d", &id); err != nil {
				return fmt.Errorf("check id %q is not an integer: %w", res.Primary.ID, err)
			}
			projectID := res.Primary.Attributes["project_id"]
			_, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
				Project: &projectID, Id: &id,
			})
			if err == nil {
				return fmt.Errorf("check %d still exists in project %s", id, projectID)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up check %d: %w", id, err)
			}
		}
		return nil
	})
}
