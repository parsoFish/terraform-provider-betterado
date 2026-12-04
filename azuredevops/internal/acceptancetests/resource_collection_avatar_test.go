//go:build (all || resource_collection_avatar) && !exclude_resource_collection_avatar

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// collectionAvatarWriteOptIn gates the live write: it changes the organization's
// avatar, which every member sees.
const collectionAvatarWriteOptIn = "AZDO_TEST_ORG_WRITE_COLLECTION_AVATAR"

func collectionAvatarTestImage(t testing.TB, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for x := 0; x < 32; x++ {
		for y := 0; y < 32; y++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encoding test image: %v", err)
	}
	return buf.Bytes()
}

func collectionAvatarResourceConfig(value string) string {
	return fmt.Sprintf(`
resource "betterado_collection_avatar" "test" {
  value = %q
}
`, value)
}

// TestAccCollectionAvatar_basic sets, updates, imports and resets the
// organization's avatar. It writes something every member sees, so it skips
// unless AZDO_TEST_ORG_WRITE_COLLECTION_AVATAR is set. When it runs it records the
// avatar served before and puts it back in t.Cleanup, then reads it back.
func TestAccCollectionAvatar_basic(t *testing.T) {
	if os.Getenv(collectionAvatarWriteOptIn) == "" {
		t.Skipf("%s not set: setting the organization's avatar changes what every member sees", collectionAvatarWriteOptIn)
	}
	live := collectionLiveClient(t)
	own, err := live.GetCollection(context.Background())
	if err != nil {
		t.Fatalf("reading the collection: %v", err)
	}
	prior, err := live.GetAvatar(context.Background(), own.ID)
	if err != nil {
		t.Fatalf("reading the current avatar: %v", err)
	}
	t.Cleanup(func() {
		now, err := live.GetAvatar(context.Background(), own.ID)
		if err == nil && bytes.Equal(now.Data, prior.Data) {
			return
		}
		if err := live.SetAvatar(context.Background(), own.ID, prior.Data); err != nil {
			t.Errorf("restoring the organization avatar: %v", err)
			return
		}
		if err := testutils.EventuallyGone(func() error {
			now, err := live.GetAvatar(context.Background(), own.ID)
			if err != nil {
				return err
			}
			if !bytes.Equal(now.Data, prior.Data) {
				return fmt.Errorf("the organization avatar is not the one served before the test yet")
			}
			return nil
		}); err != nil {
			t.Errorf("reading the restored avatar back: %v", err)
		}
	})

	first := base64.StdEncoding.EncodeToString(collectionAvatarTestImage(t, color.RGBA{R: 200, A: 255}))
	second := base64.StdEncoding.EncodeToString(collectionAvatarTestImage(t, color.RGBA{B: 200, A: 255}))
	const addr = "betterado_collection_avatar.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				now, err := live.GetAvatar(context.Background(), own.ID)
				if err != nil {
					return err
				}
				if bytes.Equal(now.Data, collectionAvatarTestImage(t, color.RGBA{B: 200, A: 255})) {
					return fmt.Errorf("the organization avatar is still the test image")
				}
				return nil
			})
		},
		Steps: []resource.TestStep{
			{
				Config: collectionAvatarResourceConfig(first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "value", first),
					resource.TestCheckResourceAttrSet(addr, "id"),
					resource.TestCheckResourceAttrPair(addr, "id", addr, "collection_id"),
					resource.TestCheckResourceAttr(addr, "content_type", "image/png"),
					resource.TestCheckResourceAttrSet(addr, "size_bytes"),
					resource.TestCheckResourceAttrSet(addr, "sha256"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[addr]
						served, err := live.GetAvatar(context.Background(), rs.Primary.ID)
						if err != nil {
							return err
						}
						if got := rs.Primary.Attributes["size_bytes"]; got != strconv.Itoa(len(served.Data)) {
							return fmt.Errorf("size_bytes = %s, the served avatar has %d bytes", got, len(served.Data))
						}
						_ = testutils.CaptureLiveEvidence("acceptance-resource-collection-avatar", "GET _apis/Organization/Collections/{collectionId}/Avatar",
							map[string]interface{}{"content_type": served.ContentType, "size_bytes": len(served.Data)})
						return nil
					},
				),
			},
			{Config: collectionAvatarResourceConfig(first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: collectionAvatarResourceConfig(second),
				Check:  resource.TestCheckResourceAttr(addr, "value", second),
			},
			{Config: collectionAvatarResourceConfig(second), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"value"}, // the service re-encodes the image it stores
			},
		},
	})
}
