package notification

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ValidateConfig rejects a custom address that the service would silently discard.
func (r *notificationSubscriptionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var address types.String
	var useCustom types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("channel_address"), &address)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("channel_use_custom_address"), &useCustom)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config notificationSubscriptionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(notifSubValidateFilterConfig(&config)...)
	if !address.IsNull() && !address.IsUnknown() && !useCustom.IsNull() && !useCustom.IsUnknown() && !useCustom.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("channel_address"), "Conflicting channel settings",
			"channel_address is set but channel_use_custom_address is false; the service discards the address "+
				"unless the custom address is switched on.")
	}
}

// ModifyPlan resolves the coupled channel_use_custom_address / channel_address pair at plan time,
// so the planned values are the ones the service returns: a configured address implies a custom
// address, and the service returns no address while the custom address is off.
func (r *notificationSubscriptionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}

	var config, plan notificationSubscriptionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state *notificationSubscriptionModel
	if !req.State.Raw.IsNull() {
		state = &notificationSubscriptionModel{}
		resp.Diagnostics.Append(req.State.Get(ctx, state)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	custom := notifSubPlanUseCustomAddress(&config, plan.ChannelUseCustomAddress, state)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("channel_use_custom_address"), custom)...)

	address := notifSubPlanAddress(&config, plan.ChannelAddress, custom, state)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("channel_address"), address)...)

	notifSubModifyFilterPlan(ctx, &config, &plan, resp)
}

func notifSubPlanUseCustomAddress(config *notificationSubscriptionModel, planned types.Bool, state *notificationSubscriptionModel) types.Bool {
	if !config.ChannelUseCustomAddress.IsNull() {
		return config.ChannelUseCustomAddress // configured (or unknown until apply)
	}
	switch {
	case config.ChannelAddress.IsUnknown():
		return types.BoolUnknown()
	case !config.ChannelAddress.IsNull():
		return types.BoolValue(true)
	case state != nil && !state.ChannelUseCustomAddress.IsNull() && !state.ChannelUseCustomAddress.IsUnknown():
		return state.ChannelUseCustomAddress
	default:
		return types.BoolValue(false)
	}
}

func notifSubPlanAddress(config *notificationSubscriptionModel, planned types.String, custom types.Bool, state *notificationSubscriptionModel) types.String {
	if !config.ChannelAddress.IsNull() || custom.IsUnknown() {
		return planned
	}
	if !custom.ValueBool() {
		return types.StringNull() // the service returns no address while the custom address is off
	}
	if state != nil && !state.ChannelAddress.IsNull() && !state.ChannelAddress.IsUnknown() {
		return state.ChannelAddress
	}
	return planned
}
