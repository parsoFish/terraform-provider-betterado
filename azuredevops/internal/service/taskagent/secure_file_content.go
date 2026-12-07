package taskagent

import (
	"context"
	"encoding/base64"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// secureFileContentValidator rejects content that is not non-empty base64.
type secureFileContentValidator struct{}

func (secureFileContentValidator) Description(_ context.Context) string {
	return "must be non-empty, standard base64 encoded content"
}

func (v secureFileContentValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (secureFileContentValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid secure file content",
			"content_base64 must be standard base64 (use filebase64(\"<path>\")): "+err.Error())
		return
	}
	if len(decoded) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty secure file content",
			"content_base64 must hold at least one byte: the service refuses an empty secure file")
	}
}

// secureFileContentReplaceModifier forces a new secure file when the configured content
// changes. It does nothing when the state holds no content: an imported file has none,
// and adopts the configured content instead of being replaced.
type secureFileContentReplaceModifier struct{}

func (secureFileContentReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when the content changes, except right after an import"
}

func (m secureFileContentReplaceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (secureFileContentReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.StateValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}
