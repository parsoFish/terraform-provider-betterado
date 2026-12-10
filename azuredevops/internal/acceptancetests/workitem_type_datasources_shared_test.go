//go:build all || data_workitem_types || data_workitem_type_categories || data_workitem_type_category || data_workitem_type_states || data_workitem_type_fields || data_workitem_type_colors_icons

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

// witTypeAccNotFound matches the diagnostics the project work item type data
// sources raise for something the service does not know.
var witTypeAccNotFound = regexp.MustCompile(`Not found|Read error`)

// witTypeAccNonBlank matches any text with a non-space character.
var witTypeAccNonBlank = regexp.MustCompile(`\S`)

// witTypeAccProjectHCL looks up the shared fixture project. The data sources
// only read, so nothing is created and there is nothing to destroy.
func witTypeAccProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}
`, SharedFixtureProjectName)
}

// witTypeAccClient builds an aggregated client from the AZDO env vars for the
// evidence captures; the provider the test harness starts runs in another process.
func witTypeAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// witTypeAccAPIURL is the REST address of a project scoped route, for the
// evidence file.
func witTypeAccAPIURL(route string) string {
	return fmt.Sprintf("%s/%s/_apis/%s", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), SharedFixtureProjectName, route)
}

// witTypeAccEntry runs check against the attribute map of the entry of a
// nested list attribute of tfNode whose key attribute equals keyValue. The
// check receives the attributes and the "<list>.<index>." prefix.
func witTypeAccEntry(tfNode, listAttr, key, keyValue string, check func(attrs map[string]string, prefix string) error) resource.TestCheckFunc {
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
			if attrs[prefix+key] == keyValue {
				return check(attrs, prefix)
			}
		}
		return fmt.Errorf("%s.%s has no entry with %s = %q (%d entries)", tfNode, listAttr, key, keyValue, count)
	}
}

// witTypeAccEntryEquals asserts the entry's attributes equal want.
func witTypeAccEntryEquals(tfNode, listAttr, key, keyValue string, want map[string]string) resource.TestCheckFunc {
	return witTypeAccEntry(tfNode, listAttr, key, keyValue, func(attrs map[string]string, prefix string) error {
		for name, wantValue := range want {
			if got := attrs[prefix+name]; got != wantValue {
				return fmt.Errorf("%s %s%s = %q, want %q", tfNode, prefix, name, got, wantValue)
			}
		}
		return nil
	})
}

// witTypeAccEntryListHas asserts that the primitive list attribute subAttr of
// the entry holds wantValue.
func witTypeAccEntryListHas(tfNode, listAttr, key, keyValue, subAttr, wantValue string) resource.TestCheckFunc {
	return witTypeAccEntry(tfNode, listAttr, key, keyValue, func(attrs map[string]string, prefix string) error {
		listPrefix := prefix + subAttr + "."
		for k, v := range attrs {
			if strings.HasPrefix(k, listPrefix) && !strings.HasSuffix(k, ".#") && v == wantValue {
				return nil
			}
		}
		return fmt.Errorf("%s %s%s does not hold %q", tfNode, prefix, subAttr, wantValue)
	})
}

// witTypeAccEntryAttrMatches asserts the entry's attribute matches re.
func witTypeAccEntryAttrMatches(tfNode, listAttr, key, keyValue, attrName string, re *regexp.Regexp) resource.TestCheckFunc {
	return witTypeAccEntry(tfNode, listAttr, key, keyValue, func(attrs map[string]string, prefix string) error {
		if got := attrs[prefix+attrName]; !re.MatchString(got) {
			return fmt.Errorf("%s %s%s = %q does not match %s", tfNode, prefix, attrName, got, re)
		}
		return nil
	})
}

// witTypeAccListAtLeast asserts the nested list of tfNode has at least n entries.
func witTypeAccListAtLeast(tfNode, listAttr string, n int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		count, err := strconv.Atoi(res.Primary.Attributes[listAttr+".#"])
		if err != nil {
			return fmt.Errorf("%s.%s.#: %w", tfNode, listAttr, err)
		}
		if count < n {
			return fmt.Errorf("%s.%s has %d entries, want at least %d", tfNode, listAttr, count, n)
		}
		return nil
	}
}
