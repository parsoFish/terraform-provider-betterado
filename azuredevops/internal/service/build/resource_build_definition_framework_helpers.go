package build

// resource_build_definition_framework_helpers.go — inline defaults, plan modifiers and
// validators for betterado_build_definition (bdFw* prefix avoids clashes with the
// bf* helpers in resource_build_folder_framework.go).

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ── Inline defaults ───────────────────────────────────────────────────────────
// Mirrors the pattern in azuredevops/internal/service/build/resource_build_folder_framework.go.
// Prefixed bdFw* to avoid conflicts with the bf* prefixed modifiers in that file.

// bdFwStaticStringImpl is a minimal defaults.String that returns a constant.
type bdFwStaticStringImpl struct{ value string }

func bdFwStaticString(v string) defaults.String { return bdFwStaticStringImpl{value: v} }

func (d bdFwStaticStringImpl) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d bdFwStaticStringImpl) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%q`", d.value)
}

func (d bdFwStaticStringImpl) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// bdFwStaticBoolImpl is a minimal defaults.Bool that returns a constant.
type bdFwStaticBoolImpl struct{ value bool }

func bdFwStaticBool(v bool) defaults.Bool { return bdFwStaticBoolImpl{value: v} }

func (d bdFwStaticBoolImpl) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d bdFwStaticBoolImpl) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%v`", d.value)
}

func (d bdFwStaticBoolImpl) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

// bdFwStaticInt64Impl is a minimal defaults.Int64 that returns a constant.
type bdFwStaticInt64Impl struct{ value int64 }

func bdFwStaticInt64(v int64) defaults.Int64 { return bdFwStaticInt64Impl{value: v} }

func (d bdFwStaticInt64Impl) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %d", d.value)
}

func (d bdFwStaticInt64Impl) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%d`", d.value)
}

func (d bdFwStaticInt64Impl) DefaultInt64(_ context.Context, _ defaults.Int64Request, resp *defaults.Int64Response) {
	resp.PlanValue = types.Int64Value(d.value)
}

// ── Inline plan-modifiers ─────────────────────────────────────────────────────

// bdFwUseStateForUnknownImpl is equivalent to stringplanmodifier.UseStateForUnknown().
type bdFwUseStateForUnknownImpl struct{}

func bdFwUseStateForUnknown() planmodifier.String { return bdFwUseStateForUnknownImpl{} }

func (bdFwUseStateForUnknownImpl) Description(_ context.Context) string {
	return "use prior state value for unknown"
}

func (bdFwUseStateForUnknownImpl) MarkdownDescription(_ context.Context) string {
	return "use prior state value for unknown"
}

func (bdFwUseStateForUnknownImpl) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// bdFwKeepStateForUnknownImpl keeps the prior state value, including null, for an unknown plan
// value once the resource exists. Unlike UseStateForUnknown it does not skip a null state, so an
// Optional+Computed attribute the service never reports stays null instead of reappearing as
// "(known after apply)" on every plan.
type bdFwKeepStateForUnknownImpl struct{}

func bdFwKeepStateForUnknown() planmodifier.String { return bdFwKeepStateForUnknownImpl{} }

func (bdFwKeepStateForUnknownImpl) Description(_ context.Context) string {
	return "keep the prior state value, including null, when the plan value is unknown"
}

func (d bdFwKeepStateForUnknownImpl) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (bdFwKeepStateForUnknownImpl) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

// bdFwKeepStateForUnknownInt64Impl is the Int64 counterpart of bdFwKeepStateForUnknownImpl.
type bdFwKeepStateForUnknownInt64Impl struct{}

func bdFwKeepStateForUnknownInt64() planmodifier.Int64 { return bdFwKeepStateForUnknownInt64Impl{} }

func (bdFwKeepStateForUnknownInt64Impl) Description(_ context.Context) string {
	return "keep the prior state value, including null, when the plan value is unknown"
}

func (d bdFwKeepStateForUnknownInt64Impl) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (bdFwKeepStateForUnknownInt64Impl) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

// bdFwKeepStateForUnknownBoolImpl is the Bool counterpart of bdFwKeepStateForUnknownImpl.
type bdFwKeepStateForUnknownBoolImpl struct{}

func bdFwKeepStateForUnknownBool() planmodifier.Bool { return bdFwKeepStateForUnknownBoolImpl{} }

func (bdFwKeepStateForUnknownBoolImpl) Description(_ context.Context) string {
	return "keep the prior state value, including null, when the plan value is unknown"
}

func (d bdFwKeepStateForUnknownBoolImpl) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (bdFwKeepStateForUnknownBoolImpl) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

// bdFwKeepWhileRepoUnchangedImpl keeps the prior value of a repository-derived computed attribute
// (url, name) only while repo_id and repo_type are unchanged; once either changes the service
// reports new values, so the plan value stays unknown.
type bdFwKeepWhileRepoUnchangedImpl struct{}

func bdFwKeepWhileRepoUnchanged() planmodifier.String { return bdFwKeepWhileRepoUnchangedImpl{} }

func (bdFwKeepWhileRepoUnchangedImpl) Description(_ context.Context) string {
	return "use the prior value while repo_id and repo_type are unchanged"
}

func (d bdFwKeepWhileRepoUnchangedImpl) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (bdFwKeepWhileRepoUnchangedImpl) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	for _, sibling := range []string{"repo_id", "repo_type"} {
		var planned, stored types.String
		if resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, req.Path.ParentPath().AtName(sibling), &planned)...); resp.Diagnostics.HasError() {
			return
		}
		if resp.Diagnostics.Append(req.State.GetAttribute(ctx, req.Path.ParentPath().AtName(sibling), &stored)...); resp.Diagnostics.HasError() {
			return
		}
		if !planned.Equal(stored) {
			return
		}
	}
	resp.PlanValue = req.StateValue
}

// bdFwRequiresReplaceImpl is equivalent to stringplanmodifier.RequiresReplace().
type bdFwRequiresReplaceImpl struct{}

func bdFwRequiresReplace() planmodifier.String { return bdFwRequiresReplaceImpl{} }

func (bdFwRequiresReplaceImpl) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (bdFwRequiresReplaceImpl) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (bdFwRequiresReplaceImpl) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ── Validators ────────────────────────────────────────────────────────────────

// bdFwStringNotWhitespace rejects empty/whitespace strings (SDKv2 StringIsNotWhiteSpace parity).
type bdFwStringNotWhitespace struct{}

func (v bdFwStringNotWhitespace) Description(_ context.Context) string {
	return "value must not be empty or whitespace"
}

func (v bdFwStringNotWhitespace) MarkdownDescription(_ context.Context) string {
	return "value must not be empty or whitespace"
}

func (v bdFwStringNotWhitespace) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.TrimSpace(req.ConfigValue.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Value must not be whitespace",
			"The value must contain at least one non-whitespace character.")
	}
}

// bdFwStringOneOf rejects values not in the allowed set (SDKv2 StringInSlice parity).
type bdFwStringOneOf struct{ values []string }

func (v bdFwStringOneOf) Description(_ context.Context) string {
	return fmt.Sprintf("value must be one of: %s", strings.Join(v.values, ", "))
}

func (v bdFwStringOneOf) MarkdownDescription(_ context.Context) string {
	return v.Description(context.Background())
}

func (v bdFwStringOneOf) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	val := req.ConfigValue.ValueString()
	for _, allowed := range v.values {
		if val == allowed {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid value",
		fmt.Sprintf("value must be one of %v, got: %q", v.values, val))
}

// bdFwPathValidator validates that a build definition folder path is correctly formatted.
// Rules (matching SDKv2 validate.Path):
//   - must not be empty
//   - must start with backslash
//   - must not end with backslash (unless it IS the root "\" path)
//   - must not contain any of: < > | : $ @ " / % + * ?
var bdFwInvalidPathRe = regexp.MustCompile(`[<>|:$@"/%+*?]`)

type bdFwPathValidator struct{}

func (v bdFwPathValidator) Description(_ context.Context) string {
	return `path must start with \ and must not contain <, >, |, :, $, @, ", /, %, +, *, or ?`
}

func (v bdFwPathValidator) MarkdownDescription(_ context.Context) string {
	return v.Description(context.Background())
}

func (v bdFwPathValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	val := req.ConfigValue.ValueString()
	if len(val) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid path", "path must not be empty")
		return
	}
	if val[0] != '\\' {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid path", "path must start with a backslash")
		return
	}
	if len(val) >= 2 && val[len(val)-1] == '\\' {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid path", "path must not end with a backslash when not the root path")
		return
	}
	if bdFwInvalidPathRe.MatchString(val) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid path",
			`path must not contain <, >, |, :, $, @, ", /, %, +, *, or ?`)
	}
}
