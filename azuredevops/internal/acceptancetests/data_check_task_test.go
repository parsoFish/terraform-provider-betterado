//go:build (all || data_check_task) && !exclude_data_check_task

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataCheckTask_refusesATaskCheckThatHasATypedType reads an Invoke Azure Function check, whose key
// the service returns in clear text, through the generic data source: the read is refused and names the
// typed data source, so the key reaches no state.
func TestAccDataCheckTask_refusesATaskCheckThatHasATypedType(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_azure_function"),
		Steps: []resource.TestStep{{
			Config: hclCheckAzureFunction(projectID, endpointName, groupName, displayName, false) + fmt.Sprintf(`
data "betterado_check_task" "test" {
  project_id = %q
  id         = betterado_check_azure_function.test.id
}
`, projectID),
			ExpectError: regexp.MustCompile(`(?s)betterado_check_azure_function`),
		}},
	})
}
