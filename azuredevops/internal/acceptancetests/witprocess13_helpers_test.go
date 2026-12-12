//go:build all || data_workitemtrackingprocess_state || data_workitemtrackingprocess_layout || data_workitemtrackingprocess_fields || resource_workitemtrackingprocess_inherited_workitemtype || data_source_workitemtrackingprocess_workitemtypes

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// witp13Client builds an aggregated client from the environment, for the read-back helpers.
func witp13Client() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// witp13CheckDestroyed is the CheckDestroy of the tests that create a process: the process (and
// with it everything customized in it) must be gone.
func witp13CheckDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
}

// witp13NestedListHas asserts that some entry of a nested list attribute of tfNode has
// key = keyValue and every attribute in want.
func witp13NestedListHas(tfNode, listAttr, key, keyValue string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		attrs := res.Primary.Attributes
		count, err := strconv.Atoi(attrs[listAttr+".#"])
		if err != nil {
			return fmt.Errorf("%s.%s.#: %w", tfNode, listAttr, err)
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("%s.%d.", listAttr, i)
			if attrs[prefix+key] != keyValue {
				continue
			}
			for name, wantValue := range want {
				if got := attrs[prefix+name]; got != wantValue {
					return fmt.Errorf("%s %s%s = %q, want %q", tfNode, prefix, name, got, wantValue)
				}
			}
			return nil
		}
		return fmt.Errorf("%s.%s has no entry with %s = %q (%d entries)", tfNode, listAttr, key, keyValue, count)
	}
}
