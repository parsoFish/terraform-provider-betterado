//go:build all || data_workitemtrackingprocess_list || data_workitemtrackingprocess_lists || data_workitemtrackingprocess_rules || data_workitemtrackingprocess_states || data_workitemtrackingprocess_process_field || data_workitemtrackingprocess_behaviors

package acceptancetests

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// regexpNotFound matches the "Not found" diagnostic the data sources raise.
var regexpNotFound = regexp.MustCompile(`Not found`)

// regexpNotFoundOrReadError matches the diagnostic for a request the service
// rejects (an unknown work item type is a 404 or a 400 depending on the route).
var regexpNotFoundOrReadError = regexp.MustCompile(`Not found|Read error`)

// checkNestedListEntry finds the entry of a nested list attribute (for example
// "states") of tfNode whose key attribute equals keyValue, then runs each
// check against that entry's attribute map. It fails when no entry matches.
func checkNestedListEntry(tfNode, listAttr, key, keyValue string, want map[string]string) resource.TestCheckFunc {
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

// checkNestedListHasAtLeast asserts the nested list of tfNode has at least n
// entries.
func checkNestedListHasAtLeast(tfNode, listAttr string, n int) resource.TestCheckFunc {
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

// checkNestedListAnyHas asserts that some entry of the nested list has
// attribute attrName equal to wantValue.
func checkNestedListAnyHas(tfNode, listAttr, attrName, wantValue string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		for k, v := range res.Primary.Attributes {
			if strings.HasPrefix(k, listAttr+".") && strings.HasSuffix(k, "."+attrName) && v == wantValue {
				return nil
			}
		}
		return fmt.Errorf("%s.%s has no entry with %s = %q", tfNode, listAttr, attrName, wantValue)
	}
}
