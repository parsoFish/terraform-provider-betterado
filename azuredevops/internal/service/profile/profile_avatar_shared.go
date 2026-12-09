package profile

import (
	"context"
	"encoding/base64"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/profileavatar"
)

// profileAvatarSettle configures the bounded wait after a write; the zero value
// means the retry package's defaults.
type profileAvatarSettle struct {
	timeout  time.Duration
	interval time.Duration
}

// profileAvatarSizes and profileAvatarFormats are the values the service accepts.
var (
	profileAvatarSizes   = []string{profileavatar.SizeSmall, profileavatar.SizeMedium, profileavatar.SizeLarge}
	profileAvatarFormats = []string{profileavatar.FormatBase64, profileavatar.FormatPNG}
)

// profileAvatarWaitUntil polls check until it reports done, the context ends or
// the timeout passes. what names the awaited condition in the timeout error.
func profileAvatarWaitUntil(ctx context.Context, cfg profileAvatarSettle, what string, check func(context.Context) (bool, error)) error {
	return retry.Until(ctx, retry.Options{What: what, Timeout: cfg.timeout, Interval: cfg.interval}, check)
}

// profileAvatarClientFor returns the avatar client for the provider's organisation.
func profileAvatarClientFor(c *client.AggregatedClient) profileavatar.Client {
	return profileavatar.NewClient(c.OrganizationURL, c.BasicAuth)
}

// profileAvatarBase64Validator rejects a value that is not a non-empty
// standard-base64 string.
type profileAvatarBase64Validator struct{}

func (profileAvatarBase64Validator) Description(context.Context) string {
	return "value must be a non-empty standard base64 string (the encoded image)"
}

func (v profileAvatarBase64Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v profileAvatarBase64Validator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString())
	if err != nil || len(decoded) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid avatar image", v.Description(ctx))
	}
}
