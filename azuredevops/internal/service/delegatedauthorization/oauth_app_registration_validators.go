package delegatedauthorization

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// oauthAppRegistrationPublicKeyValidator accepts certificate data: base64,
// optionally wrapped in PEM armour and line breaks.
type oauthAppRegistrationPublicKeyValidator struct{}

var _ validator.String = oauthAppRegistrationPublicKeyValidator{}

func (oauthAppRegistrationPublicKeyValidator) Description(_ context.Context) string {
	return "must be base64 certificate data, optionally PEM armoured"
}

func (v oauthAppRegistrationPublicKeyValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v oauthAppRegistrationPublicKeyValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := oauthAppRegistrationCheckPublicKey(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid public_key", err.Error()+"; "+v.Description(ctx))
	}
}

type oauthAppRegistrationPublicKeyError string

func (e oauthAppRegistrationPublicKeyError) Error() string { return string(e) }

// oauthAppRegistrationCheckPublicKey reports why certificate data is not base64.
func oauthAppRegistrationCheckPublicKey(value string) error {
	var body strings.Builder
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "-----") {
			continue
		}
		body.WriteString(line)
	}
	if body.Len() == 0 {
		return oauthAppRegistrationPublicKeyError("the value holds no certificate data")
	}
	if _, err := base64.StdEncoding.DecodeString(body.String()); err != nil {
		return oauthAppRegistrationPublicKeyError("the certificate data is not valid base64")
	}
	return nil
}
