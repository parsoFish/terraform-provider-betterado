package wiki

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ModifyPlan keeps version and versions consistent on update. Both are
// Optional+Computed views of the same server list (version is its first
// entry), so when one is configured the other must be planned from it rather
// than carried over from state, otherwise the applied value would differ from
// the plan.
func (r *WikiResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Nothing to reconcile on create (every computed value is unknown) or destroy.
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}

	var plan, state, config wikiModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	switch {
	case config.Versions.IsUnknown():
		plan.Version = types.StringUnknown()
	case !config.Versions.IsNull():
		if names := desiredVersions(&config); len(names) > 0 {
			plan.Version = types.StringValue(names[0])
		}
	case config.Version.IsUnknown():
		plan.Versions = types.ListUnknown(types.StringType)
	case !config.Version.IsNull() && config.Version.ValueString() != "" && !config.Version.Equal(state.Version):
		// A changed single version replaces the published list.
		plan.Versions = types.ListValueMust(types.StringType, []attr.Value{config.Version})
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}
