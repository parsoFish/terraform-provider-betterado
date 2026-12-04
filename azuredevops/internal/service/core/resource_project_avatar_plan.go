package core

import (
	"context"
	"encoding/base64"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// projectAvatarProjectIDPattern matches a project id.
var projectAvatarProjectIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// projectAvatarImageValidator rejects an image that is empty or not base64.
type projectAvatarImageValidator struct{}

var _ validator.String = projectAvatarImageValidator{}

func (projectAvatarImageValidator) Description(context.Context) string {
	return "must be a non-empty base64 encoded image"
}

func (v projectAvatarImageValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (projectAvatarImageValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid avatar image", "The image must be base64 encoded: "+err.Error())
		return
	}
	if len(decoded) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid avatar image", "The image is empty.")
	}
}

// projectAvatarImageHashModifier plans image_sha256 from the planned image, so
// the hash is known at plan time and changes only when the image does.
type projectAvatarImageHashModifier struct{}

var _ planmodifier.String = projectAvatarImageHashModifier{}

func (projectAvatarImageHashModifier) Description(context.Context) string {
	return "the SHA-256 follows the image"
}

func (m projectAvatarImageHashModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (projectAvatarImageHashModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	var image types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("image"), &image)...)
	if resp.Diagnostics.HasError() || image.IsNull() || image.IsUnknown() {
		return
	}
	if hash := projectAvatarHash(image.ValueString()); hash != "" {
		resp.PlanValue = types.StringValue(hash)
	}
}
