//go:build (all || resource_organization_properties) && !exclude_resource_organization_properties

package acceptancetests

import (
	"fmt"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	organizationPropertiesAccNode = "betterado_organization_properties.test"
	// organizationPropertiesAccEvidenceURL names the route the read-back uses; the
	// organization name is left out of the captured evidence.
	organizationPropertiesAccEvidenceURL = "https://vssps.dev.azure.com/{organization}/_apis/Organization/Organizations/Me?api-version=7.1-preview.1"
)

// organizationPropertiesAccBag reads the property bag of the organization record
// straight from the service, as strings.
func organizationPropertiesAccBag() (map[string]string, error) {
	c, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return nil, err
	}
	name, err := organizationPropertiesAccOrgName(os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return nil, err
	}
	org, err := c.OrganizationClient.GetParentOrganization(c.Ctx, name)
	if err != nil {
		return nil, err
	}
	bag := map[string]string{}
	for k, v := range org.Properties {
		bag[k] = fmt.Sprint(v)
	}
	return bag, nil
}

func organizationPropertiesAccOrgName(orgURL string) (string, error) {
	u, err := url.Parse(orgURL)
	if err != nil {
		return "", fmt.Errorf("parsing AZDO_ORG_SERVICE_URL: %w", err)
	}
	name := strings.Split(strings.Trim(u.Path, "/"), "/")[0]
	if name == "" {
		return "", fmt.Errorf("AZDO_ORG_SERVICE_URL has no organization name")
	}
	return name, nil
}

// TestAccOrganizationProperties_basic sets two properties under test-acc names on
// the organization record, reads them back, updates (change, add, remove), imports
// and destroys. It touches nothing but its own property names: the bag as it was
// before the test is read first and compared with the bag after destroy.
func TestAccOrganizationProperties_basic(t *testing.T) {
	keyA, keyB, keyC := testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()
	var before map[string]string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			bag, err := organizationPropertiesAccBag()
			if err != nil {
				t.Fatalf("reading the organization property bag before the test: %v", err)
			}
			before = bag
			t.Cleanup(func() {
				after, err := organizationPropertiesAccBag()
				if err != nil {
					t.Errorf("reading the organization property bag after the test: %v", err)
					return
				}
				if !reflect.DeepEqual(before, after) {
					t.Errorf("the organization property bag was not restored: before %v, after %v", before, after)
				}
			})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             organizationPropertiesAccCheckDestroy(keyA, keyB, keyC),
		Steps: []resource.TestStep{
			{
				Config: hclOrganizationProperties(map[string]string{keyA: "first", keyB: "second"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(organizationPropertiesAccNode, "id"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties.%", "2"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyA, "first"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyB, "second"),
					organizationPropertiesAccCheckLive(map[string]string{keyA: "first", keyB: "second"}, nil),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclOrganizationProperties(map[string]string{keyA: "first", keyB: "second"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: change one value, drop one name, add one.
			{
				Config: hclOrganizationProperties(map[string]string{keyA: "changed", keyC: "third"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties.%", "2"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyA, "changed"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyC, "third"),
					organizationPropertiesAccCheckLive(map[string]string{keyA: "changed", keyC: "third"}, []string{keyB}),
				),
			},
			{
				Config:             hclOrganizationProperties(map[string]string{keyA: "changed", keyC: "third"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by organization id adopts the whole bag, which holds nothing else.
			{
				ResourceName:      organizationPropertiesAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclOrganizationProperties(props map[string]string) string {
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	body := ""
	for _, k := range keys {
		body += fmt.Sprintf("    %q = %q\n", k, props[k])
	}
	return fmt.Sprintf(`
resource "betterado_organization_properties" "test" {
  properties = {
%s  }
}
`, body)
}

// organizationPropertiesAccCheckLive asserts, by reading the organization record
// from the service, that want is on it and none of gone is.
func organizationPropertiesAccCheckLive(want map[string]string, gone []string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		bag, err := organizationPropertiesAccBag()
		if err != nil {
			return err
		}
		for k, v := range want {
			if got, ok := bag[k]; !ok || got != v {
				return fmt.Errorf("organization property %q: want %q, the service has %q (present: %v)", k, v, got, ok)
			}
		}
		for _, k := range gone {
			if _, ok := bag[k]; ok {
				return fmt.Errorf("organization property %q must be gone, the service still has it", k)
			}
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-organization-properties", organizationPropertiesAccEvidenceURL, want)
		return nil
	}
}

func organizationPropertiesAccCheckDestroy(keys ...string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			bag, err := organizationPropertiesAccBag()
			if err != nil {
				return err
			}
			for _, k := range keys {
				if _, ok := bag[k]; ok {
					return fmt.Errorf("organization property %q still exists after destroy", k)
				}
			}
			return nil
		})
	}
}
