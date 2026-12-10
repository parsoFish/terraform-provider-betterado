//go:build (all || data_security_namespaces) && !exclude_data_security_namespaces

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const dataSecurityNamespacesTfNode = "data.betterado_security_namespaces.test"

// dataSecurityNamespacesKnownName is a namespace every organization has; its
// GenericRead action (bit 2) is part of the service contract.
const dataSecurityNamespacesKnownName = "Git Repositories"

func TestAccDataSecurityNamespaces_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaces_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(dataSecurityNamespacesTfNode, "namespaces.#"),
					resource.TestCheckNoResourceAttr(dataSecurityNamespacesTfNode, "local_only"),
					dataSecurityNamespacesMatchAPI(dataSecurityNamespacesTfNode, nil),
					dataSecurityNamespacesKnownNamespace(dataSecurityNamespacesTfNode),
				),
			},
			{
				// Idempotency: a second plan of the same config is empty.
				Config:             hclDataSecurityNamespaces_basic(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDataSecurityNamespaces_localOnly(t *testing.T) {
	localOnly := true
	notLocalOnly := false
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaces_localOnly(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataSecurityNamespacesTfNode, "local_only", "true"),
					dataSecurityNamespacesMatchAPI(dataSecurityNamespacesTfNode, &localOnly),
				),
			},
			{
				Config:             hclDataSecurityNamespaces_localOnly(true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Update: dropping the filter back to false lists every namespace again.
				Config: hclDataSecurityNamespaces_localOnly(false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataSecurityNamespacesTfNode, "local_only", "false"),
					dataSecurityNamespacesMatchAPI(dataSecurityNamespacesTfNode, &notLocalOnly),
				),
			},
		},
	})
}

// dataSecurityNamespacesQueryAPI lists the namespaces straight from the service.
func dataSecurityNamespacesQueryAPI(localOnly *bool) ([]security.SecurityNamespaceDescription, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	list, err := clients.SecurityClient.QuerySecurityNamespaces(context.Background(), security.QuerySecurityNamespacesArgs{LocalOnly: localOnly})
	if err != nil {
		return nil, err
	}
	if list == nil {
		return nil, fmt.Errorf("the service returned no namespace list")
	}
	return *list, nil
}

// dataSecurityNamespacesMatchAPI asserts the data source lists exactly the
// namespaces the service returns, with every field the schema exposes.
func dataSecurityNamespacesMatchAPI(tfNode string, localOnly *bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("not found: %s", tfNode)
		}
		attrs := rs.Primary.Attributes

		apiList, err := dataSecurityNamespacesQueryAPI(localOnly)
		if err != nil {
			return fmt.Errorf("querying security namespaces: %w", err)
		}
		if len(apiList) == 0 {
			return fmt.Errorf("the service returned no security namespaces")
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/securitynamespaces?api-version=7.1"
		_ = testutils.CaptureLiveEvidence("acceptance-data-security-namespaces", url, apiList)

		count, err := strconv.Atoi(attrs["namespaces.#"])
		if err != nil || count != len(apiList) {
			return fmt.Errorf("namespaces.# = %q, the service lists %d", attrs["namespaces.#"], len(apiList))
		}

		indexByID := map[string]int{}
		for i := 0; i < count; i++ {
			indexByID[attrs[fmt.Sprintf("namespaces.%d.id", i)]] = i
		}
		for _, ns := range apiList {
			if ns.NamespaceId == nil {
				return fmt.Errorf("the service returned a namespace without an id: %v", ns.Name)
			}
			idx, found := indexByID[ns.NamespaceId.String()]
			if !found {
				return fmt.Errorf("namespace %s (%v) is missing from state", ns.NamespaceId, ns.Name)
			}
			if err := dataSecurityNamespacesCompare(attrs, idx, ns); err != nil {
				return err
			}
		}
		return nil
	}
}

func dataSecurityNamespacesCompare(attrs map[string]string, idx int, ns security.SecurityNamespaceDescription) error {
	prefix := fmt.Sprintf("namespaces.%d.", idx)
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	num := func(p *int) string {
		if p == nil {
			return ""
		}
		return strconv.Itoa(*p)
	}
	flag := func(p *bool) string {
		if p == nil {
			return ""
		}
		return strconv.FormatBool(*p)
	}
	// An absent value is a null in state: the flatmap has no key for it.
	want := map[string]string{
		"name":                 str(ns.Name),
		"display_name":         str(ns.DisplayName),
		"dataspace_category":   str(ns.DataspaceCategory),
		"element_length":       num(ns.ElementLength),
		"extension_type":       str(ns.ExtensionType),
		"is_remotable":         flag(ns.IsRemotable),
		"read_permission":      num(ns.ReadPermission),
		"separator_value":      str(ns.SeparatorValue),
		"structure_value":      num(ns.StructureValue),
		"system_bit_mask":      num(ns.SystemBitMask),
		"use_token_translator": flag(ns.UseTokenTranslator),
		"write_permission":     num(ns.WritePermission),
	}
	for key, w := range want {
		if got := attrs[prefix+key]; got != w {
			return fmt.Errorf("namespace %s: %s = %q, the service says %q", str(ns.Name), key, got, w)
		}
	}

	var apiActions []security.ActionDefinition
	if ns.Actions != nil {
		apiActions = *ns.Actions
	}
	if got := attrs[prefix+"actions.#"]; got != strconv.Itoa(len(apiActions)) {
		return fmt.Errorf("namespace %s: actions.# = %q, the service lists %d", str(ns.Name), got, len(apiActions))
	}
	for i, a := range apiActions {
		ap := fmt.Sprintf("%sactions.%d.", prefix, i)
		wantNS := ""
		if a.NamespaceId != nil {
			wantNS = a.NamespaceId.String()
		}
		for key, w := range map[string]string{
			"name": str(a.Name), "display_name": str(a.DisplayName), "bit": num(a.Bit), "namespace_id": wantNS,
		} {
			if got := attrs[ap+key]; got != w {
				return fmt.Errorf("namespace %s action %d: %s = %q, the service says %q", str(ns.Name), i, key, got, w)
			}
		}
	}
	return nil
}

// dataSecurityNamespacesKnownNamespace pins a namespace every organization has:
// its name, its GenericRead action and bit.
func dataSecurityNamespacesKnownNamespace(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("not found: %s", tfNode)
		}
		attrs := rs.Primary.Attributes
		count, err := strconv.Atoi(attrs["namespaces.#"])
		if err != nil {
			return fmt.Errorf("namespaces.# is not a number: %q", attrs["namespaces.#"])
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("namespaces.%d.", i)
			if attrs[prefix+"name"] != dataSecurityNamespacesKnownName {
				continue
			}
			actions, err := strconv.Atoi(attrs[prefix+"actions.#"])
			if err != nil || actions == 0 {
				return fmt.Errorf("%s lists no actions", dataSecurityNamespacesKnownName)
			}
			for j := 0; j < actions; j++ {
				if attrs[fmt.Sprintf("%sactions.%d.name", prefix, j)] == "GenericRead" {
					if bit := attrs[fmt.Sprintf("%sactions.%d.bit", prefix, j)]; bit != "2" {
						return fmt.Errorf("%s GenericRead bit = %q, want 2", dataSecurityNamespacesKnownName, bit)
					}
					return nil
				}
			}
			return fmt.Errorf("%s has no GenericRead action", dataSecurityNamespacesKnownName)
		}
		return fmt.Errorf("namespace %q not listed", dataSecurityNamespacesKnownName)
	}
}

func hclDataSecurityNamespaces_basic() string {
	return `
data "betterado_security_namespaces" "test" {}
`
}

func hclDataSecurityNamespaces_localOnly(localOnly bool) string {
	return fmt.Sprintf(`
data "betterado_security_namespaces" "test" {
  local_only = %t
}
`, localOnly)
}
