//go:build (all || resource_collection_properties) && !exclude_resource_collection_properties

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func collectionPropertiesConfig(first, second, firstValue string) string {
	entries := fmt.Sprintf("%q = %q", first, firstValue)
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
// (value "" asserts the key is absent).
func collectionPropertiesCheckLive(t *testing.T, key, value string) error {
	own, err := collectionLiveClient(t).GetCollection(context.Background())
	if err != nil {
		return err
	}
	got, present := own.Properties[key]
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
	const addr = "betterado_collection_properties.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				for _, key := range []string{keyA, keyB} {
					if err := collectionPropertiesCheckLive(t, key, ""); err != nil {
						return err
					}
				}
				return nil
			})
		},
		Steps: []resource.TestStep{
			{
				Config: collectionPropertiesConfig(keyA, "", "first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(addr, "id"),
					resource.TestCheckResourceAttrPair(addr, "id", addr, "collection_id"),
					resource.TestCheckResourceAttr(addr, "properties.%", "1"),
					resource.TestCheckResourceAttr(addr, "properties."+keyA, "first"),
					func(*terraform.State) error {
						own, err := collectionLiveClient(t).GetCollection(context.Background())
						if err != nil {
							return err
						}
						_ = testutils.CaptureLiveEvidence("acceptance-resource-collection-properties", "GET _apis/Organization/Collections/Me (properties)",
							map[string]interface{}{"test_key_present": own.Properties[keyA] != nil})
						return collectionPropertiesCheckLive(t, keyA, "first")
					},
				),
			},
			{Config: collectionPropertiesConfig(keyA, "", "first"), PlanOnly: true, ExpectNonEmptyPlan: false},
			// Update: change one value and add a second key.
			{
				Config: collectionPropertiesConfig(keyA, keyB, "changed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "properties.%", "2"),
					resource.TestCheckResourceAttr(addr, "properties."+keyA, "changed"),
					resource.TestCheckResourceAttr(addr, "properties."+keyB, "second"),
					func(*terraform.State) error { return collectionPropertiesCheckLive(t, keyA, "changed") },
					func(*terraform.State) error { return collectionPropertiesCheckLive(t, keyB, "second") },
				),
			},
			{Config: collectionPropertiesConfig(keyA, keyB, "changed"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			// Update: drop the second key; it leaves the bag.
			{
				Config: collectionPropertiesConfig(keyA, "", "changed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "properties.%", "1"),
					func(*terraform.State) error {
						return testutils.EventuallyGone(func() error { return collectionPropertiesCheckLive(t, keyB, "") })
					},
				),
			},
		},
	})
}
