//go:build all || resource_serviceendpoint_snyk || resource_serviceendpoint_sonarcloud

package acceptancetests

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Helpers of the Snyk and SonarCloud service endpoint acceptance tests.

// checkSvcEpSnykSonarCloudReadBack reads the endpoint behind the resource node
// straight from the API and compares its type, URL, name and description with
// what the configuration set. An empty wantURL skips the URL comparison.
func checkSvcEpSnykSonarCloudReadBack(tfNode, wantType, wantURL, wantName, wantDescription string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, ep, ok := fetchSvcEpForEvidence(s, tfNode)
		if !ok {
			return fmt.Errorf("%s: the service endpoint could not be read back from the API", tfNode)
		}
		var problems []string
		check := func(field string, got *string, want string) {
			if got == nil || *got != want {
				value := "<nil>"
				if got != nil {
					value = *got
				}
				problems = append(problems, fmt.Sprintf("%s: API has %q, want %q", field, value, want))
			}
		}
		check("type", ep.Type, wantType)
		check("name", ep.Name, wantName)
		check("description", ep.Description, wantDescription)
		if wantURL != "" {
			check("url", ep.Url, wantURL)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%s read back from the API: %s", tfNode, strings.Join(problems, "; "))
		}
		return nil
	}
}
