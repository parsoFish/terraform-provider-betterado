//go:build (all || resource_organization_properties) && !exclude_resource_organization_properties

package acceptancetests

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

const (
	organizationPropertiesAccNode = "betterado_organization_properties.test"
	// organizationPropertiesAccWildcard asks the record for every property it has.
	organizationPropertiesAccWildcard = "*"
)

// organizationPropertiesAccSeedValue is what the seeded property holds before
// the resource adopts it.
const organizationPropertiesAccSeedValue = "original"

// organizationPropertiesAccSeed gives the record of the scope a property the
// test's resource will manage, and removes it when the test ends.
func organizationPropertiesAccSeed(t *testing.T, scope organization.Scope, name string) {
	t.Helper()
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	c, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
	if err != nil {
		t.Fatalf("building the test client: %v", err)
	}
	org, err := organizationPropertiesAccOrgName(orgURL)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := c.OrganizationClient.GetRecord(context.Background(), org, scope, []string{"*"})
	if err != nil || rec.Id == nil {
		t.Fatalf("reading the record of the %s scope: %v", scope, err)
	}
	patch := func(op string, value interface{}) error {
		return c.OrganizationClient.UpdateProperties(context.Background(), org, scope, *rec.Id, []organization.PropertyPatchOperation{{Op: op, Path: "/" + name, Value: value}})
	}
	if err := patch("add", organizationPropertiesAccSeedValue); err != nil {
		t.Fatalf("seeding the property: %v", err)
	}
	t.Cleanup(func() {
		if err := patch("remove", nil); err != nil {
			t.Errorf("removing the seeded property: %v", err)
		}
	})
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

// organizationPropertiesAccBag reads the named properties of the record of the
// scope straight from the service, as the service wraps them.
func organizationPropertiesAccBag(scope organization.Scope, names ...string) (map[string]string, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	c, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
	if err != nil {
		return nil, err
	}
	name, err := organizationPropertiesAccOrgName(orgURL)
	if err != nil {
		return nil, err
	}
	rec, err := c.OrganizationClient.GetRecord(context.Background(), name, scope, names)
	if err != nil {
		return nil, err
	}
	bag := map[string]string{}
	for k, v := range rec.Properties {
		bag[k] = fmt.Sprint(v)
	}
	return bag, nil
}

// organizationPropertiesAccFind finds a property of a bag by name, ignoring case:
// the service upper-cases the first letter of a name it stores.
func organizationPropertiesAccFind(bag map[string]string, name string) (string, bool) {
	for k, v := range bag {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return "", false
}

// organizationPropertiesAccFixtureName reports whether a property name is a test
// fixture of some run (the service upper-cases its first letter): other runs
// write and remove their own at the same time, so the restore check leaves them
// out. This test's own names are checked by CheckDestroy.
func organizationPropertiesAccFixtureName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "test-acc-") || strings.HasPrefix(lower, "test_acc_")
}

// organizationPropertiesAccServiceOwnedName reports whether a property name is
// owned by the service (SystemProperty.*, such as CreationVerification): the
// service changes these by itself, so the restore check leaves them out.
func organizationPropertiesAccServiceOwnedName(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "systemproperty.")
}

// organizationPropertiesAccIgnoredName reports whether the restore check leaves
// a name out: another run's fixture, or a property the service maintains.
func organizationPropertiesAccIgnoredName(name string) bool {
	return organizationPropertiesAccFixtureName(name) || organizationPropertiesAccServiceOwnedName(name)
}

// organizationPropertiesAccChangedNames lists the names whose value differs
// between two bags, never the values, leaving out fixture and service-owned names.
func organizationPropertiesAccChangedNames(before, after map[string]string) []string {
	var changed []string
	for k, v := range before {
		if organizationPropertiesAccIgnoredName(k) {
			continue
		}
		if got, ok := after[k]; !ok || got != v {
			changed = append(changed, k)
		}
	}
	for k := range after {
		if organizationPropertiesAccIgnoredName(k) {
			continue
		}
		if _, ok := before[k]; !ok {
			changed = append(changed, k)
		}
	}
	sort.Strings(changed)
	return changed
}

func TestAccOrganizationProperties_organization(t *testing.T) {
	organizationPropertiesAccRun(t, organization.ScopeOrganization)
}

func TestAccOrganizationProperties_collection(t *testing.T) {
	organizationPropertiesAccRun(t, organization.ScopeCollection)
}

// TestAccOrganizationProperties_restoreFilter holds the whole-bag restore filter:
// fixture and service-owned names never count as changed, anything else does.
func TestAccOrganizationProperties_restoreFilter(t *testing.T) {
	before := map[string]string{
		"Keep.Same":                           "1",
		"Keep.Moved":                          "1",
		"Keep.Removed":                        "1",
		"SystemProperty.CreationVerification": "10",
		"systemproperty.Other":                "a",
		"Test-acc-aaaa":                       "x",
	}
	after := map[string]string{
		"Keep.Same":                           "1",
		"Keep.Moved":                          "2",
		"Keep.Added":                          "1",
		"SystemProperty.CreationVerification": "11",
		"SystemProperty.New":                  "z",
		"test_acc_bbbb":                       "y",
	}
	got := organizationPropertiesAccChangedNames(before, after)
	want := []string{"Keep.Added", "Keep.Moved", "Keep.Removed"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("changed names = %v, want %v", got, want)
	}
	if got := organizationPropertiesAccChangedNames(before, before); len(got) != 0 {
		t.Fatalf("identical bags reported changes: %v", got)
	}
}

// organizationPropertiesAccRun sets two properties under test-acc names on the
// record of the scope, reads them back, updates (change, add, remove), imports
// and destroys. It touches nothing but its own property names: the whole bag as it
// was before the test is read first and compared with the bag after destroy.
func organizationPropertiesAccRun(t *testing.T, scope organization.Scope) {
	keyA, keyB, keyC, keyS := testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()
	var before map[string]string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			bag, err := organizationPropertiesAccBag(scope, organizationPropertiesAccWildcard)
			if err != nil {
				t.Fatalf("reading the property bag before the test: %v", err)
			}
			before = bag
			organizationPropertiesAccSeed(t, scope, keyS)
			t.Cleanup(func() {
				after, err := organizationPropertiesAccBag(scope, organizationPropertiesAccWildcard)
				if err != nil {
					t.Errorf("reading the property bag after the test: %v", err)
					return
				}
				if changed := organizationPropertiesAccChangedNames(before, after); len(changed) > 0 {
					t.Errorf("the %s property bag was not restored, these names differ: %v", scope, changed)
				}
			})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             organizationPropertiesAccCheckDestroy(scope, keyS, keyA, keyB, keyC),
		Steps: []resource.TestStep{
			{
				Config: hclOrganizationProperties(scope, map[string]string{keyA: "first", keyB: "second", keyS: "managed"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(organizationPropertiesAccNode, "id"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "scope", string(scope)),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties.%", "3"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyA, "first"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyB, "second"),
					organizationPropertiesAccCheckLive(scope, map[string]string{keyA: "first", keyB: "second", keyS: "managed"}, nil),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclOrganizationProperties(scope, map[string]string{keyA: "first", keyB: "second", keyS: "managed"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: change one value, drop one name, add one.
			{
				Config: hclOrganizationProperties(scope, map[string]string{keyA: "changed", keyC: "third", keyS: "managed"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties.%", "3"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyA, "changed"),
					resource.TestCheckResourceAttr(organizationPropertiesAccNode, "properties."+keyC, "third"),
					organizationPropertiesAccCheckLive(scope, map[string]string{keyA: "changed", keyC: "third", keyS: "managed"}, []string{keyB}),
				),
			},
			{
				Config:             hclOrganizationProperties(scope, map[string]string{keyA: "changed", keyC: "third", keyS: "managed"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<record id>/<name>,<name>": the names are the managed set.
			{
				ResourceName:      organizationPropertiesAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[organizationPropertiesAccNode]
					if !ok {
						return "", fmt.Errorf("%s not in state", organizationPropertiesAccNode)
					}
					return rs.Primary.Attributes["id"] + "/" + keyA + "," + keyC + "," + keyS, nil
				},
			},
		},
	})
}

func hclOrganizationProperties(scope organization.Scope, props map[string]string) string {
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	body := "{\n"
	for _, k := range keys {
		body += fmt.Sprintf("    %q = %q\n", k, props[k])
	}
	body += "  }"
	if scope == organization.ScopeCollection {
		return fmt.Sprintf(`
resource "betterado_organization_properties" "test" {
  scope      = "collection"
  properties = %s
}
`, body)
	}
	// The organization scope is the default: leave it out.
	return fmt.Sprintf(`
resource "betterado_organization_properties" "test" {
  properties = %s
}
`, body)
}

// organizationPropertiesAccCheckLive asserts, by reading the record from the
// service, that want is on it and none of gone is.
func organizationPropertiesAccCheckLive(scope organization.Scope, want map[string]string, gone []string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		names := append([]string{}, gone...)
		for k := range want {
			names = append(names, k)
		}
		bag, err := organizationPropertiesAccBag(scope, names...)
		if err != nil {
			return err
		}
		for k, v := range want {
			// The service wraps a value as map[$type:... $value:...].
			if got, _ := organizationPropertiesAccFind(bag, k); !strings.Contains(got, "$value:"+v) {
				return fmt.Errorf("%s property %q: want %q, the service has %q", scope, k, v, got)
			}
		}
		for _, k := range gone {
			if _, ok := organizationPropertiesAccFind(bag, k); ok {
				return fmt.Errorf("%s property %q must be gone, the service still has it", scope, k)
			}
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-organization-properties",
			"https://vssps.dev.azure.com/{organization}/_apis/Organization/"+map[organization.Scope]string{organization.ScopeOrganization: "Organizations", organization.ScopeCollection: "Collections"}[scope]+"/Me?propertyNames={names}",
			want)
		return nil
	}
}

// organizationPropertiesAccCheckDestroy reads the bag back after destroy: the
// seeded property (the first key) holds the value it had before the resource
// adopted it, and every other key is gone.
func organizationPropertiesAccCheckDestroy(scope organization.Scope, seeded string, keys ...string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			bag, err := organizationPropertiesAccBag(scope, append([]string{seeded}, keys...)...)
			if err != nil {
				return err
			}
			if got, ok := organizationPropertiesAccFind(bag, seeded); !ok || !strings.Contains(got, "$value:"+organizationPropertiesAccSeedValue) {
				return fmt.Errorf("%s property %q is %q (present: %t) after destroy, want the recorded %q", scope, seeded, got, ok, organizationPropertiesAccSeedValue)
			}
			for _, k := range keys {
				if _, ok := organizationPropertiesAccFind(bag, k); ok {
					return fmt.Errorf("%s property %q still exists after destroy", scope, k)
				}
			}
			return nil
		})
	}
}
