//go:build all || data_check_configuration || resource_check_securefile

package acceptancetests

import (
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// checkConfigAccCheckDestroyed asserts, with a retry for the service's eventual
// consistency, that no check of the given resource types is left.
func checkConfigAccCheckDestroyed(resourceTypes ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			for _, rt := range resourceTypes {
				if err := testutils.CheckPipelineCheckDestroyed(rt)(s); err != nil {
					return err
				}
			}
			return nil
		})
	}
}
