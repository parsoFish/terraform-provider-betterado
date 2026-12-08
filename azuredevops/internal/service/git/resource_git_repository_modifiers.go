package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ---- plan-modifier / default helpers ----------------------------------------

type gitStringDefault struct{ value string }

func gitDefaultString(v string) defaults.String { return gitStringDefault{v} }
func (d gitStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d gitStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d gitStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

type gitBoolDefault struct{ value bool }

func gitDefaultBool(v bool) defaults.Bool { return gitBoolDefault{v} }
func (d gitBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d gitBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d gitBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

type gitUseStateString struct{}

func gitStateString() planmodifier.String { return gitUseStateString{} }
func (m gitUseStateString) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateString) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type gitUseStateBoolMod struct{}

func gitStateBool() planmodifier.Bool { return gitUseStateBoolMod{} }
func (m gitUseStateBoolMod) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateBoolMod) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateBoolMod) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type gitUseStateInt64Mod struct{}

func gitStateInt64() planmodifier.Int64 { return gitUseStateInt64Mod{} }
func (m gitUseStateInt64Mod) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateInt64Mod) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateInt64Mod) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type gitRequiresReplaceMod struct{}

func gitRequiresReplace() planmodifier.String { return gitRequiresReplaceMod{} }
func (m gitRequiresReplaceMod) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceMod) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceMod) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type gitRequiresReplaceBoolMod struct{}

func gitRequiresReplaceBool() planmodifier.Bool { return gitRequiresReplaceBoolMod{} }
func (m gitRequiresReplaceBoolMod) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceBoolMod) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceBoolMod) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.StateValue.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type gitRequiresReplaceInt64Mod struct{}

func gitRequiresReplaceInt64() planmodifier.Int64 { return gitRequiresReplaceInt64Mod{} }
func (m gitRequiresReplaceInt64Mod) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceInt64Mod) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceInt64Mod) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.StateValue.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// gitParentRequiresReplaceMod replaces the repository when its fork relationship changes: the
// parent of a fork, or a repository that is not a fork becoming one. The service stores a parent
// only for a fork, so for any other repository the value is configuration the service never saw
// (2.0.2 made every such configuration carry a placeholder) and editing it replaces nothing.
type gitParentRequiresReplaceMod struct{}

func gitParentRequiresReplace() planmodifier.String { return gitParentRequiresReplaceMod{} }

func (m gitParentRequiresReplaceMod) Description(_ context.Context) string {
	return "forces replacement when the parent of a fork changes or a repository becomes a fork"
}

func (m gitParentRequiresReplaceMod) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m gitParentRequiresReplaceMod) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if !req.StateValue.IsNull() && strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		return
	}
	if req.StateValue.IsNull() && req.PlanValue.IsNull() {
		return
	}
	var isFork types.Bool
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("is_fork"), &isFork)...)
	var initialization types.List
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("initialization"), &initialization)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if isFork.ValueBool() || gitInitTypeIsFork(ctx, initialization) {
		resp.RequiresReplace = true
	}
}

// gitInitTypeIsFork reports whether the first initialization block asks for a fork.
func gitInitTypeIsFork(ctx context.Context, initialization types.List) bool {
	if initialization.IsNull() || initialization.IsUnknown() {
		return false
	}
	var blocks []initializationModel
	if initialization.ElementsAs(ctx, &blocks, false).HasError() || len(blocks) == 0 {
		return false
	}
	return !blocks[0].InitType.IsUnknown() && strings.EqualFold(blocks[0].InitType.ValueString(), string(RepoInitTypeValues.Fork))
}

// gitRenamed reports whether the planned name differs from the stored one: the clone and web
// URLs carry the repository name, so a rename is the only update that changes them.
func gitRenamed(ctx context.Context, state tfsdk.State, plan tfsdk.Plan) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	var stateName, planName types.String
	diags.Append(state.GetAttribute(ctx, path.Root("name"), &stateName)...)
	diags.Append(plan.GetAttribute(ctx, path.Root("name"), &planName)...)
	return !stateName.Equal(planName), diags
}

// gitStateUnlessRenamedString keeps the stored value of a name-derived URL while the name is unchanged.
type gitStateUnlessRenamedString struct{}

func gitKeepURLUnlessRenamed() planmodifier.String { return gitStateUnlessRenamedString{} }
func (m gitStateUnlessRenamedString) Description(_ context.Context) string {
	return "uses the prior state value unless the repository is renamed"
}

func (m gitStateUnlessRenamedString) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m gitStateUnlessRenamedString) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	renamed, diags := gitRenamed(ctx, req.State, req.Plan)
	resp.Diagnostics.Append(diags...)
	if !renamed && !diags.HasError() {
		resp.PlanValue = req.StateValue
	}
}

// gitStateUnlessRenamedList is the list form of gitStateUnlessRenamedString.
type gitStateUnlessRenamedList struct{}

func gitKeepURLsUnlessRenamed() planmodifier.List { return gitStateUnlessRenamedList{} }
func (m gitStateUnlessRenamedList) Description(_ context.Context) string {
	return "uses the prior state value unless the repository is renamed"
}

func (m gitStateUnlessRenamedList) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m gitStateUnlessRenamedList) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	renamed, diags := gitRenamed(ctx, req.State, req.Plan)
	resp.Diagnostics.Append(diags...)
	if !renamed && !diags.HasError() {
		resp.PlanValue = req.StateValue
	}
}
