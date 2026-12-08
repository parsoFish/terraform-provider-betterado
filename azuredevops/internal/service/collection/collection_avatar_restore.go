package collection

import (
	"context"
	"encoding/base64"
	"fmt"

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
		Matches:  func(want, got collectionAvatarPrior) bool { return want.Image == got.Image },
		Gone:     orgcollection.IsNotFound,
		Timeout:  cfg.timeout,
		Interval: cfg.interval,
	})
}
