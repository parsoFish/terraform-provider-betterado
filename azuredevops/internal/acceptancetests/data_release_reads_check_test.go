//go:build all || data_release_artifact_types || data_release_definition_environment_templates || data_release_approvals || data_release_changes || data_release_definition_environments || data_release_definition_revision

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// releaseReadsAccListItems returns the elements of the nested list attribute `list` of the data
// source at node, each as a map of its flattened attribute names to values.
func releaseReadsAccListItems(s *terraform.State, node, list string) ([]map[string]string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	attrs := res.Primary.Attributes
	count, err := strconv.Atoi(attrs[list+".#"])
	if err != nil {
		return nil, fmt.Errorf("%s: %s.# is %q: %w", node, list, attrs[list+".#"], err)
	}
	items := make([]map[string]string, count)
	for i := range items {
		items[i] = map[string]string{}
		prefix := fmt.Sprintf("%s.%d.", list, i)
		for k, v := range attrs {
			if strings.HasPrefix(k, prefix) {
				items[i][strings.TrimPrefix(k, prefix)] = v
			}
		}
	}
	return items, nil
}

// releaseReadsAccCheckListItem asserts the list attribute holds exactly one element whose
// keyAttr equals keyValue and that element carries every attribute of want.
func releaseReadsAccCheckListItem(node, list, keyAttr, keyValue string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		items, err := releaseReadsAccListItems(s, node, list)
		if err != nil {
			return err
		}
		var matches []map[string]string
		for _, item := range items {
			if item[keyAttr] == keyValue {
				matches = append(matches, item)
			}
		}
		if len(matches) != 1 {
			return fmt.Errorf("%s.%s: %d elements with %s=%q, want 1 (of %d)", node, list, len(matches), keyAttr, keyValue, len(items))
		}
		keys := make([]string, 0, len(want))
		for k := range want {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if got := matches[0][k]; got != want[k] {
				return fmt.Errorf("%s.%s[%s=%q].%s = %q, want %q", node, list, keyAttr, keyValue, k, got, want[k])
			}
		}
		return nil
	}
}

// releaseReadsAccReleaseHostURL is the organisation URL on the release (vsrm) host, for evidence only.
func releaseReadsAccReleaseHostURL() string {
	org := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	return strings.Replace(org, "://dev.azure.com", "://vsrm.dev.azure.com", 1)
}

// releaseReadsAccCheckDefinitionsGone asserts every betterado_release_definition of the state is
// gone. The service can answer a lookup of a deleted object with an empty body, so the check looks at
// the object, not only at the error, and waits for the service to settle.
func releaseReadsAccCheckDefinitionsGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_definition" {
			continue
		}
		projectID := res.Primary.Attributes["project_id"]
		defID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("release definition ID %q cannot be parsed: %w", res.Primary.ID, err)
		}
		if err := testutils.EventuallyGone(func() error {
			def, err := clients.ReleaseClient.GetReleaseDefinition(context.Background(), releaseapi.GetReleaseDefinitionArgs{Project: &projectID, DefinitionId: &defID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading release definition %d after destroy: %w", defID, err)
			}
			if def != nil && def.Id != nil {
				return fmt.Errorf("release definition %d still exists after destroy", defID)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
