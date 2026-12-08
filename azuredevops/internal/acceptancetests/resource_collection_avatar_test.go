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
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func collectionAvatarTestImage(t testing.TB, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 220, 220))
	for x := 0; x < 220; x++ {
		for y := 0; y < 220; y++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encoding test image: %v", err)
	}
	return buf.Bytes()
}

// collectionAvatarSamePicture reports whether two served images are the same
// picture: the service re-encodes every upload, so the bytes never match, the
// size and pixels do.
func collectionAvatarSamePicture(a, b []byte) bool {
	imgA, errA := png.Decode(bytes.NewReader(a))
	imgB, errB := png.Decode(bytes.NewReader(b))
	if errA != nil || errB != nil {
		return bytes.Equal(a, b)
	}
	if imgA.Bounds().Size() != imgB.Bounds().Size() {
		return false
	}
	ba, bb := imgA.Bounds(), imgB.Bounds()
	for y := 0; y < ba.Dy(); y++ {
		for x := 0; x < ba.Dx(); x++ {
			r1, g1, b1, a1 := imgA.At(ba.Min.X+x, ba.Min.Y+y).RGBA()
			r2, g2, b2, a2 := imgB.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false
			}
		}
	}
	return true
}

func collectionAvatarResourceConfig(value string) string {
	return fmt.Sprintf(`
resource "betterado_collection_avatar" "test" {
  value = %q
}
`, value)
}

// TestAccCollectionAvatar_basic sets, updates, imports and resets the
// organization's avatar. It writes something every member sees, which the
// operator allows for the organization's logo only when the prior logo can be read
// back as bytes: it records the avatar served before, puts it back in t.Cleanup
// and reads it back, and it skips instead of writing when the prior avatar cannot
// be read. It runs alone (LIVE_PARALLEL=1).
func TestAccCollectionAvatar_basic(t *testing.T) {
	live := collectionLiveClient(t)
	own, err := live.GetCollection(context.Background())
	if err != nil {
		t.Fatalf("reading the collection: %v", err)
	}
	prior, err := live.GetAvatar(context.Background(), own.ID)
	if err != nil || len(prior.Data) == 0 {
		t.Skipf("the current organization avatar cannot be read back as bytes to restore (err=%v): not writing", err)
	}
	t.Cleanup(func() {
		now, err := live.GetAvatar(context.Background(), own.ID)
		if err == nil && collectionAvatarSamePicture(now.Data, prior.Data) {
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
			if !collectionAvatarSamePicture(now.Data, prior.Data) {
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
	// The digest the service served for the test image after the update step,
	// recorded from state. The service re-encodes what it stores, so the generated
	// bytes never equal the served ones; the recorded digest does.
	var servedTestDigest string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// Destroy puts the avatar the organization served before the resource
		// adopted it back: it is read back through the API.
		CheckDestroy: func(_ *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				now, err := live.GetAvatar(context.Background(), own.ID)
				if err != nil {
					return err
				}
				if !collectionAvatarSamePicture(now.Data, prior.Data) {
					return fmt.Errorf("the organization avatar is not the one served before the test after destroy (%d bytes, want %d)", len(now.Data), len(prior.Data))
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
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "value", second),
					func(s *terraform.State) error {
						servedTestDigest = s.RootModule().Resources[addr].Primary.Attributes["sha256"]
						if servedTestDigest == "" {
							return fmt.Errorf("sha256 is not set after the update step")
						}
						return nil
					},
				),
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
