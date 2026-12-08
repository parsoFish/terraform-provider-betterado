//go:build (all || resource_collection_properties) && !exclude_resource_collection_properties

package acceptancetests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

func collectionPropertiesConfig(seed, first, second, firstValue string) string {
	entries := fmt.Sprintf("%q = %q\n    %q = \"managed\"", first, firstValue, seed)
	if second != "" {
		entries += fmt.Sprintf("\n    %q = \"second\"", second)
	}
	return fmt.Sprintf(`
resource "betterado_collection_properties" "test" {
  properties = {
    %s
  }
}
`, entries)
}

// collectionPropertiesCheckLive asserts the live property bag holds key=value
// (value "" asserts the key is absent). The service keys the bag
// case-insensitively and types the values, so both are normalised here.
func collectionPropertiesCheckLive(t *testing.T, key, value string) error {
	// The service answers reads from replicas that lag a write by a few seconds.
	return testutils.EventuallyGone(func() error { return collectionPropertiesReadLive(t, key, value) })
}

func collectionPropertiesReadLive(t *testing.T, key, value string) error {
	own, err := collectionLiveClient(t).GetCollectionWithProperties(context.Background())
	if err != nil {
		return err
	}
	var got interface{}
	present := false
	for k, v := range own.Properties {
		if strings.EqualFold(k, key) {
			got, present = v, true
		}
	}
	if typed, ok := got.(map[string]interface{}); ok {
		got = typed["$value"]
	}
	switch {
	case value == "" && present:
		return fmt.Errorf("property %q is still in the organization's property bag", key)
	case value != "" && !present:
		return fmt.Errorf("property %q is not in the organization's property bag", key)
	case value != "" && fmt.Sprint(got) != value:
		return fmt.Errorf("property %q = %v, want %q", key, got, value)
	}
	return nil
}

// TestAccCollectionProperties_basic sets properties under test-owned keys in the
// organization's property bag, updates and removes one, imports, and checks the
// keys are gone after destroy. It creates and removes exactly its own keys; the
// bag's other contents are not read or changed.
func TestAccCollectionProperties_basic(t *testing.T) {
	keyA := testutils.GenerateResourceName()
	keyB := testutils.GenerateResourceName()
	keyS := testutils.GenerateResourceName()
	const addr = "betterado_collection_properties.test"

	// The bag holds a property under keyS before the resource adopts it; destroy
	// must put its value back (the destroy check reads it through the API).
	seedLive := collectionLiveClient(t)
	seedOwn, err := seedLive.GetCollection(context.Background())
	if err != nil {
		t.Fatalf("reading the collection: %v", err)
	}
	if err := seedLive.PatchProperties(context.Background(), seedOwn.ID, []orgcollection.PropertyPatchOperation{{Op: "add", Path: "/" + keyS, Value: "original"}}); err != nil {
		t.Fatalf("seeding the property: %v", err)
	}

	// Belt and braces: whatever the run did, remove exactly this test's keys at the
	// end (the service accepts the removal of a key that is not there).
	t.Cleanup(func() {
		live := collectionLiveClient(t)
		own, err := live.GetCollection(context.Background())
		if err != nil {
			t.Errorf("reading the collection for cleanup: %v", err)
			return
		}
		ops := []orgcollection.PropertyPatchOperation{{Op: "remove", Path: "/" + keyA}, {Op: "remove", Path: "/" + keyB}, {Op: "remove", Path: "/" + keyS}}
		if err := live.PatchProperties(context.Background(), own.ID, ops); err != nil {
			t.Errorf("removing the test's own property keys: %v", err)
		}
	})

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			for _, key := range []string{keyA, keyB} {
				if err := collectionPropertiesCheckLive(t, key, ""); err != nil {
					return err
				}
			}
			// The property the bag held before the resource adopted it is back.
			return collectionPropertiesCheckLive(t, keyS, "original")
		},
		Steps: []resource.TestStep{
			{
				Config: collectionPropertiesConfig(keyS, keyA, "", "first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(addr, "id"),
					resource.TestCheckResourceAttrPair(addr, "id", addr, "collection_id"),
					resource.TestCheckResourceAttr(addr, "properties.%", "2"),
					resource.TestCheckResourceAttr(addr, "properties."+keyA, "first"),
					func(*terraform.State) error {
						if err := collectionPropertiesCheckLive(t, keyA, "first"); err != nil {
							return err
						}
						_ = testutils.CaptureLiveEvidence("acceptance-resource-collection-properties", "GET _apis/Organization/Collections/Me?propertyNames=*",
							map[string]interface{}{"test_key_present": true})
						return nil
					},
				),
			},
			{Config: collectionPropertiesConfig(keyS, keyA, "", "first"), PlanOnly: true, ExpectNonEmptyPlan: false},
			// Update: change one value and add a second key.
			{
				Config: collectionPropertiesConfig(keyS, keyA, keyB, "changed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "properties.%", "3"),
					resource.TestCheckResourceAttr(addr, "properties."+keyA, "changed"),
					resource.TestCheckResourceAttr(addr, "properties."+keyB, "second"),
					func(*terraform.State) error { return collectionPropertiesCheckLive(t, keyA, "changed") },
					func(*terraform.State) error { return collectionPropertiesCheckLive(t, keyB, "second") },
				),
			},
			{Config: collectionPropertiesConfig(keyS, keyA, keyB, "changed"), PlanOnly: true, ExpectNonEmptyPlan: false},
			// Import names the keys to manage; the rest of the bag is not touched.
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[addr]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", addr)
					}
					return rs.Primary.ID + "/" + keyA + "," + keyB + "," + keyS, nil
				},
			},
			// Update: drop the second key; it leaves the bag.
			{
				Config: collectionPropertiesConfig(keyS, keyA, "", "changed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "properties.%", "2"),
					func(*terraform.State) error { return collectionPropertiesCheckLive(t, keyB, "") },
				),
			},
		},
	})
}
