//go:build (all || resource_collection) && !exclude_resource_collection

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// collectionRenameOptIn gates the live rename: it changes the organization's name
// and therefore its URL, which cannot be put back from a test that runs inside it.
const collectionRenameOptIn = "AZDO_TEST_ORG_WRITE_COLLECTION"

// collectionOwnerOptIn gates the live ownership transfer. Its value is the id of
// the identity that receives the organization: the transfer cannot be undone from
// a test, because the credentials it runs with may no longer own the organization.
const collectionOwnerOptIn = "AZDO_TEST_ORG_WRITE_COLLECTION_OWNER"

// collectionExplicitOwnerConfig names the owner the organization already has, read
// at run time, so the attribute is set without anything being transferred.
const collectionExplicitOwnerConfig = `
data "betterado_client_config" "org" {}

resource "betterado_collection" "test" {
  name     = data.betterado_client_config.org.name
  owner_id = data.betterado_client_config.org.owner_id
}
`

const collectionAdoptConfig = `
data "betterado_client_config" "org" {}

resource "betterado_collection" "test" {
  name = data.betterado_client_config.org.name
}
`

// TestAccCollection_adopt adopts the organization the credentials belong to under
// its own current name. That path writes nothing (a name that already matches is
// not renamed, and destroy only removes the resource from state), so it runs
// without an opt-in. It checks the computed fields, idempotency and import, and
// that the organization is still there after destroy.
func TestAccCollection_adopt(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_collection")
	const addr = "betterado_collection.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			own, err := collectionLiveClient(t).GetCollection(context.Background())
			if err != nil {
				return fmt.Errorf("the organization must still exist after destroy: %w", err)
			}
			if own.ID == "" {
				return fmt.Errorf("the organization record has no id after destroy")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: collectionAdoptConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(addr, "name", "data.betterado_client_config.org", "name"),
					resource.TestCheckResourceAttrPair(addr, "id", "data.betterado_client_config.org", "id"),
					resource.TestCheckResourceAttrPair(addr, "status", "data.betterado_client_config.org", "status"),
					resource.TestCheckResourceAttrPair(addr, "owner_id", "data.betterado_client_config.org", "owner_id"),
					resource.TestCheckResourceAttrSet(addr, "date_created"),
					resource.TestCheckResourceAttrSet(addr, "last_updated"),
					resource.TestCheckResourceAttrSet(addr, "preferred_region"),
					resource.TestCheckResourceAttrSet(addr, "preferred_geography"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[addr]
						live, err := collectionLiveClient(t).GetCollection(context.Background())
						if err != nil {
							return err
						}
						if rs.Primary.Attributes["id"] != live.ID || rs.Primary.Attributes["name"] != live.Name {
							return fmt.Errorf("state does not match the live collection record")
						}
						_ = testutils.CaptureLiveEvidence("acceptance-resource-collection", "GET _apis/Organization/Collections/Me",
							map[string]interface{}{"status": live.Status, "preferred_region": live.PreferredRegion})
						return nil
					},
				),
			},
			{Config: collectionAdoptConfig, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				// owner_id set to the current owner: read back, nothing transferred.
				Config: collectionExplicitOwnerConfig,
				Check:  resource.TestCheckResourceAttrPair(addr, "owner_id", "data.betterado_client_config.org", "owner_id"),
			},
			{Config: collectionExplicitOwnerConfig, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccCollection_rename renames the organization. It skips unless
// AZDO_TEST_ORG_WRITE_COLLECTION is set: the organization's name and URL belong to
// the people who use it and the rename cannot be undone from inside the test.
func TestAccCollection_rename(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_collection")
	if os.Getenv(collectionRenameOptIn) == "" {
		t.Skipf("%s not set: renaming the organization changes its URL for everyone", collectionRenameOptIn)
	}
	name := testutils.GenerateResourceName()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf("resource \"betterado_collection\" \"test\" {\n  name = %q\n}\n", name),
				Check:  resource.TestCheckResourceAttr("betterado_collection.test", "name", name),
			},
		},
	})
}

// TestAccCollection_transferOwnership transfers the organization to another
// identity. It skips unless AZDO_TEST_ORG_WRITE_COLLECTION_OWNER holds that
// identity's id: ownership of the organization belongs to people, and the
// credentials this test runs with can lose their access when it is handed over.
func TestAccCollection_transferOwnership(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_collection")
	newOwner := os.Getenv(collectionOwnerOptIn)
	if newOwner == "" {
		t.Skipf("%s not set: transferring the organization changes who owns it and may lock the credentials out", collectionOwnerOptIn)
	}
	const addr = "betterado_collection.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_client_config" "org" {}

resource "betterado_collection" "test" {
  name     = data.betterado_client_config.org.name
  owner_id = %q
}
`, newOwner),
				Check: resource.TestCheckResourceAttr(addr, "owner_id", newOwner),
			},
		},
	})
}
