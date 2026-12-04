//go:build all || data_git_repository_forks || data_git_repository_items || data_git_repository_refs || data_git_repository_tree || data_git_templates

package acceptancetests

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// gitListingElement finds the element of a nested list in a resource's flat state
// whose key attribute equals value, and returns that element's attributes.
func gitListingElement(s *terraform.State, node, list, key, value string) (map[string]string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	pattern := regexp.MustCompile("^" + regexp.QuoteMeta(list) + `\.(\d+)\.` + regexp.QuoteMeta(key) + "$")
	for attr, v := range rs.Primary.Attributes {
		m := pattern.FindStringSubmatch(attr)
		if m == nil || v != value {
			continue
		}
		prefix := fmt.Sprintf("%s.%s.", list, m[1])
		element := map[string]string{}
		for a, av := range rs.Primary.Attributes {
			if strings.HasPrefix(a, prefix) {
				element[strings.TrimPrefix(a, prefix)] = av
			}
		}
		return element, nil
	}
	return nil, fmt.Errorf("%s: no element of %s with %s = %q (have %v)", node, list, key, value, gitListingKeys(rs.Primary.Attributes, list, key))
}

func gitListingKeys(attrs map[string]string, list, key string) []string {
	pattern := regexp.MustCompile("^" + regexp.QuoteMeta(list) + `\.\d+\.` + regexp.QuoteMeta(key) + "$")
	var keys []string
	for a, v := range attrs {
		if pattern.MatchString(a) {
			keys = append(keys, v)
		}
	}
	sort.Strings(keys)
	return keys
}

// gitListingCheckElement asserts that the list has an element identified by key = value
// and that the element carries the expected attribute values.
func gitListingCheckElement(node, list, key, value string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		element, err := gitListingElement(s, node, list, key, value)
		if err != nil {
			return err
		}
		for k, v := range want {
			if element[k] != v {
				return fmt.Errorf("%s: %s[%s=%s].%s = %q, want %q", node, list, key, value, k, element[k], v)
			}
		}
		return nil
	}
}

// gitListingCheckNoElement asserts that the list has no element with key = value.
func gitListingCheckNoElement(node, list, key, value string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if _, err := gitListingElement(s, node, list, key, value); err == nil {
			return fmt.Errorf("%s: %s unexpectedly has an element with %s = %q", node, list, key, value)
		}
		return nil
	}
}
