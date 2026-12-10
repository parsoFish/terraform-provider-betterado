//go:build all || data_workitem_icons || data_workitem_recyclebin || data_workitem_relation_types || data_workitem_tags || data_workitem_templates || data_workitem_type

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// witCatalogAccClient builds an AggregatedClient from the AZDO env vars for the
// read-back and evidence helpers (ProtoV6ProviderFactories does not expose Meta).
func witCatalogAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// witCatalogAccOrgURL is the organisation URL without a trailing slash.
func witCatalogAccOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// witCatalogAccProject is HCL looking up the shared fixture project.
func witCatalogAccProject() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}
`, SharedFixtureProjectName)
}

// witCatalogAccListHas asserts that some element of a nested list attribute of
// a resource or data source in state has field == want, for example
// witCatalogAccListHas(node, "tags", "name", name).
func witCatalogAccListHas(node, list, field, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		pattern := regexp.MustCompile("^" + regexp.QuoteMeta(list) + `\.[0-9]+\.` + regexp.QuoteMeta(field) + "$")
		for key, value := range res.Primary.Attributes {
			if pattern.MatchString(key) && value == want {
				return nil
			}
		}
		return fmt.Errorf("%s: no element of %s has %s = %q", node, list, field, want)
	}
}

// witCatalogAccCount asserts that a list attribute of a data source holds
// exactly the number of elements the live API returned.
func witCatalogAccCount(node, list string, apiCount func() (int, error)) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		got, err := strconv.Atoi(res.Primary.Attributes[list+".#"])
		if err != nil {
			return fmt.Errorf("%s: %s.# is not a number: %w", node, list, err)
		}
		want, err := apiCount()
		if err != nil {
			return fmt.Errorf("reading the live API: %w", err)
		}
		if got != want {
			return fmt.Errorf("%s: %s has %d elements, the live API returned %d", node, list, got, want)
		}
		return nil
	}
}

// witCatalogAccAtLeast asserts that a list attribute of a data source holds at
// least min elements. Used where other tests change the list concurrently in
// the shared project, so an exact count against the API would race.
func witCatalogAccAtLeast(node, list string, min int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		got, err := strconv.Atoi(res.Primary.Attributes[list+".#"])
		if err != nil {
			return fmt.Errorf("%s: %s.# is not a number: %w", node, list, err)
		}
		if got < min {
			return fmt.Errorf("%s: %s has %d elements, want at least %d", node, list, got, min)
		}
		return nil
	}
}
