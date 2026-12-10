//go:build (all || data_source_security_namespace) && !exclude_data_source_security_namespace

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// TestAccDataSecurityNamespaceFramework looks the same namespace up by name and
// by id and compares every attribute with what the service returns.
func TestAccDataSecurityNamespaceFramework(t *testing.T) {
	const (
		byName = "data.betterado_security_namespace.project"
		byID   = "data.betterado_security_namespace.project_by_id"
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceFramework("Project"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byName, "name", "Project"),
					resource.TestCheckResourceAttrSet(byName, "display_name"),
					resource.TestCheckResourceAttrSet(byName, "actions.#"),
					resource.TestCheckResourceAttrPair(byID, "id", byName, "id"),
					resource.TestCheckResourceAttr(byID, "name", "Project"),
					checkSecurityNamespaceMatchesAPI(byName),
					checkSecurityNamespaceMatchesAPI(byID),
				),
			},
			{
				Config:             hclDataSecurityNamespaceFramework("Project"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataSecurityNamespaceFramework_lookupKeys proves that a name shared by
// two namespaces is an error that names both ids, and that exactly one of id and
// name is accepted.
func TestAccDataSecurityNamespaceFramework_lookupKeys(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataSecurityNamespaceFramework("ReleaseManagement"),
				ExpectError: regexp.MustCompile(`security namespaces are named "ReleaseManagement"`),
			},
			{
				Config: `
data "betterado_security_namespace" "both" {
  name = "Project"
  id   = "00000000-0000-0000-0000-000000000000"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*(id|name)`),
			},
			{
				Config: `
data "betterado_security_namespace" "neither" {
}
`,
				ExpectError: regexp.MustCompile(`(?s)Missing Attribute Configuration.*(id|name)`),
			},
		},
	})
}

func hclDataSecurityNamespaceFramework(name string) string {
	return fmt.Sprintf(`
data "betterado_security_namespace" "project" {
  name = %[1]q
}

data "betterado_security_namespace" "project_by_id" {
  id = data.betterado_security_namespace.project.id
}
`, name)
}

// checkSecurityNamespaceMatchesAPI reads the namespace straight from the service
// and compares every attribute the data source exposes with it.
func checkSecurityNamespaceMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource not found: %s", tfNode)
		}
		attrs := rs.Primary.Attributes

		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}
		all, err := clients.SecurityClient.QuerySecurityNamespaces(context.Background(), security.QuerySecurityNamespacesArgs{})
		if err != nil {
			return fmt.Errorf("querying security namespaces: %w", err)
		}
		var found *security.SecurityNamespaceDescription
		for i, ns := range *all {
			if ns.NamespaceId != nil && ns.NamespaceId.String() == attrs["id"] {
				found = &(*all)[i]
			}
		}
		if found == nil {
			return fmt.Errorf("namespace %s not returned by the service", attrs["id"])
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-security-namespace",
			fmt.Sprintf("%s/_apis/securitynamespaces/%s?api-version=7.1", orgURL, attrs["id"]), found)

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
		boolean := func(p *bool) string {
			if p == nil {
				return ""
			}
			return strconv.FormatBool(*p)
		}
		expected := map[string]string{
			"name":                 str(found.Name),
			"display_name":         str(found.DisplayName),
			"dataspace_category":   str(found.DataspaceCategory),
			"element_length":       num(found.ElementLength),
			"extension_type":       str(found.ExtensionType),
			"is_remotable":         boolean(found.IsRemotable),
			"read_permission":      num(found.ReadPermission),
			"separator_value":      str(found.SeparatorValue),
			"structure_value":      num(found.StructureValue),
			"system_bit_mask":      num(found.SystemBitMask),
			"use_token_translator": boolean(found.UseTokenTranslator),
			"write_permission":     num(found.WritePermission),
		}
		for key, want := range expected {
			if want == "" {
				continue
			}
			if got := attrs[key]; got != want {
				return fmt.Errorf("%s: state has %q, service returned %q", key, got, want)
			}
		}
		if found.Actions == nil || len(*found.Actions) == 0 {
			return fmt.Errorf("service returned no actions for namespace %s", attrs["id"])
		}
		if got := attrs["actions.#"]; got != strconv.Itoa(len(*found.Actions)) {
			return fmt.Errorf("actions.#: state has %q, service returned %d", got, len(*found.Actions))
		}
		for i, action := range *found.Actions {
			if action.NamespaceId == nil {
				continue
			}
			if got := attrs[fmt.Sprintf("actions.%d.namespace_id", i)]; got != action.NamespaceId.String() {
				return fmt.Errorf("actions.%d.namespace_id: state has %q, service returned %q", i, got, action.NamespaceId.String())
			}
		}
		return nil
	}
}
