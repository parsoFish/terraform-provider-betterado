//go:build (all || data_collection_avatar) && !exclude_data_collection_avatar

package acceptancetests

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const collectionAvatarDataAddr = "data.betterado_collection_avatar.test"

// TestAccDataCollectionAvatar reads the organization's avatar through the data
// source, by default and by explicit collection id, and compares it with a
// direct read of the same route. It writes nothing.
func TestAccDataCollectionAvatar(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_collection_avatar" "test" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(collectionAvatarDataAddr, "id"),
					resource.TestCheckResourceAttrSet(collectionAvatarDataAddr, "collection_id"),
					resource.TestCheckResourceAttrPair(collectionAvatarDataAddr, "id", collectionAvatarDataAddr, "collection_id"),
					resource.TestCheckResourceAttr(collectionAvatarDataAddr, "content_type", "image/png"),
					resource.TestCheckResourceAttrSet(collectionAvatarDataAddr, "value"),
					resource.TestCheckResourceAttrSet(collectionAvatarDataAddr, "sha256"),
					collectionAvatarDataMatchesLive(t, collectionAvatarDataAddr),
				),
			},
			{
				Config: `
data "betterado_client_config" "org" {}

data "betterado_collection_avatar" "test" {
  collection_id = data.betterado_client_config.org.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(collectionAvatarDataAddr, "collection_id", "data.betterado_client_config.org", "id"),
					resource.TestCheckResourceAttr(collectionAvatarDataAddr, "content_type", "image/png"),
					resource.TestCheckResourceAttrSet(collectionAvatarDataAddr, "sha256"),
				),
			},
		},
	})
}

// collectionAvatarDataMatchesLive compares the data source with a direct read of
// the avatar route and captures the evidence (size and digest only).
func collectionAvatarDataMatchesLive(t *testing.T, addr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not found in state", addr)
		}
		live, err := collectionLiveClient(t).GetAvatar(context.Background(), rs.Primary.Attributes["collection_id"])
		if err != nil {
			return fmt.Errorf("reading the avatar directly: %w", err)
		}
		if got, want := rs.Primary.Attributes["value"], base64.StdEncoding.EncodeToString(live.Data); got != want {
			return fmt.Errorf("data source value differs from the live avatar (%d vs %d base64 characters)", len(got), len(want))
		}
		if got := rs.Primary.Attributes["size_bytes"]; got != strconv.Itoa(len(live.Data)) {
			return fmt.Errorf("size_bytes = %s, live avatar has %d bytes", got, len(live.Data))
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-collection-avatar", "GET _apis/Organization/Collections/{collectionId}/Avatar",
			map[string]interface{}{"content_type": live.ContentType, "size_bytes": len(live.Data)})
		return nil
	}
}
