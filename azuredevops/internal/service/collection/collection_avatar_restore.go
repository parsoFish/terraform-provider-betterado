package collection

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

const (
	// collectionAvatarPriorKey is the private-state key of the avatar the
	// collection served before Terraform first set one.
	collectionAvatarPriorKey = "prior_avatar"
	// collectionAvatarMaxPriorBytes bounds the image kept in private state.
	collectionAvatarMaxPriorBytes = 512 * 1024
)

// collectionAvatarPrior is the avatar the collection served when the resource
// adopted it, as the service serves it (re-encoded). The service gives no sign
// of whether it is a generated default or an uploaded image, so the image itself
// is what is put back.
type collectionAvatarPrior struct {
	Image string `json:"image"` // base64
}

// collectionAvatarPriorOf records the image the service serves now. An image too
// large to keep is an error: it could not be put back.
func collectionAvatarPriorOf(collectionID string, img *orgcollection.Image) (collectionAvatarPrior, error) {
	if img == nil || len(img.Data) == 0 {
		return collectionAvatarPrior{}, fmt.Errorf("collection %q serves no avatar image, so it could not be put back on destroy", collectionID)
	}
	if len(img.Data) > collectionAvatarMaxPriorBytes {
		return collectionAvatarPrior{}, fmt.Errorf("the avatar of collection %q is %d bytes, more than the %d bytes kept to put it back on destroy", collectionID, len(img.Data), collectionAvatarMaxPriorBytes)
	}
	return collectionAvatarPrior{Image: base64.StdEncoding.EncodeToString(img.Data)}, nil
}

// restorePrior uploads the recorded avatar again and reads it back: the served
// image must be the recorded one. A resource without a record (an imported one)
// leaves the avatar as it is.
func (r *collectionAvatarResource) restorePrior(ctx context.Context, store adoption.Store, collectionID string) diag.Diagnostics {
	cfg := r.settle.withDefaults()
	return adoption.Restore(ctx, store, adoption.Plan[collectionAvatarPrior]{
		What: fmt.Sprintf("avatar of collection %s", collectionID),
		Key:  collectionAvatarPriorKey,
		Put: func(ctx context.Context, want collectionAvatarPrior) error {
			image, err := base64.StdEncoding.DecodeString(want.Image)
			if err != nil {
				return fmt.Errorf("decoding the recorded avatar: %w", err)
			}
			return r.avatars.SetAvatar(ctx, collectionID, image)
		},
		Get: func(ctx context.Context) (collectionAvatarPrior, error) {
			img, err := r.avatars.GetAvatar(ctx, collectionID)
			if err != nil {
				return collectionAvatarPrior{}, err
			}
			return collectionAvatarPrior{Image: base64.StdEncoding.EncodeToString(img.Data)}, nil
		},
		Matches:  func(want, got collectionAvatarPrior) bool { return collectionAvatarSameImage(want.Image, got.Image) },
		Gone:     orgcollection.IsNotFound,
		Timeout:  cfg.timeout,
		Interval: cfg.interval,
	})
}

// collectionAvatarSameImage reports whether two recorded images (base64) are the
// same picture. The service re-encodes every upload, so the bytes of a restored
// avatar differ from the recorded ones; two PNGs are the same picture when their
// size and every pixel agree. Anything that is not a PNG is compared by bytes.
func collectionAvatarSameImage(a, b string) bool {
	if a == b {
		return true
	}
	rawA, errA := base64.StdEncoding.DecodeString(a)
	rawB, errB := base64.StdEncoding.DecodeString(b)
	if errA != nil || errB != nil {
		return false
	}
	imgA, errA := png.Decode(bytes.NewReader(rawA))
	imgB, errB := png.Decode(bytes.NewReader(rawB))
	if errA != nil || errB != nil {
		return false
	}
	return collectionAvatarSamePixels(imgA, imgB)
}

func collectionAvatarSamePixels(a, b image.Image) bool {
	if a.Bounds().Size() != b.Bounds().Size() {
		return false
	}
	ba, bb := a.Bounds(), b.Bounds()
	for y := 0; y < ba.Dy(); y++ {
		for x := 0; x < ba.Dx(); x++ {
			ar, ag, ab, aa := a.At(ba.Min.X+x, ba.Min.Y+y).RGBA()
			br, bg, bbb, ba2 := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			if ar != br || ag != bg || ab != bbb || aa != ba2 {
				return false
			}
		}
	}
	return true
}
