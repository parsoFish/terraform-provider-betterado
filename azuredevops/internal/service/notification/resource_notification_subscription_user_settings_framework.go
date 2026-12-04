package notification

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ resource.Resource                = &notificationSubscriptionUserSettingsResource{}
	_ resource.ResourceWithConfigure   = &notificationSubscriptionUserSettingsResource{}
	_ resource.ResourceWithImportState = &notificationSubscriptionUserSettingsResource{}
)

// notificationUserSettingsIDSeparator joins the subscription id and the user id
// into the resource id and the import address.
const notificationUserSettingsIDSeparator = "/"

// notificationUserSettingsOptedOutDefault is the value a deleted resource
// restores: a shared subscription delivers to every member unless opted out.
const notificationUserSettingsOptedOutDefault = false

// notificationUserSettingsUUIDPattern matches the canonical form of an identity id.
var notificationUserSettingsUUIDPattern = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`,
)

// notificationSubscriptionUserSettingsResource implements
// betterado_notification_subscription_user_settings.
type notificationSubscriptionUserSettingsResource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriptionUserSettingsResource returns the framework resource
// for betterado_notification_subscription_user_settings.
func NewNotificationSubscriptionUserSettingsResource() resource.Resource {
	return &notificationSubscriptionUserSettingsResource{}
}

// notificationSubscriptionUserSettingsModel is the Terraform state model.
type notificationSubscriptionUserSettingsModel struct {
	ID             types.String `tfsdk:"id"`
	SubscriptionID types.String `tfsdk:"subscription_id"`
	UserID         types.String `tfsdk:"user_id"`
	OptedOut       types.Bool   `tfsdk:"opted_out"`
}

func (r *notificationSubscriptionUserSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscription_user_settings"
}

func (r *notificationSubscriptionUserSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one user's opt-in or opt-out of a shared (team or default) Azure DevOps " +
			"notification subscription. The service has no delete for these settings: destroying the " +
			"resource opts the user back in. Read-back is served only for the identity the provider " +
			"authenticates as, so set `user_id` to that identity.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The `<subscription_id>/<user_id>` pair.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"subscription_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the shared subscription (one that can be opted out of).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"user_id": schema.StringAttribute{
				Required:    true,
				Description: "The identity id (a GUID) of the user the setting applies to.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(notificationUserSettingsUUIDPattern, "must be a GUID"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"opted_out": schema.BoolAttribute{
				Required:    true,
				Description: "Whether the user is opted out of the subscription and receives none of its notifications.",
			},
		},
	}
}

func (r *notificationSubscriptionUserSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *notificationSubscriptionUserSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan notificationSubscriptionUserSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, diags := r.write(plan, plan.OptedOut.ValueBool())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *notificationSubscriptionUserSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state notificationSubscriptionUserSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "NotificationClient is nil; cannot read.")
		return
	}

	subscriptionID := state.SubscriptionID.ValueString()
	sub, err := r.client.NotificationClient.GetSubscription(r.client.Ctx, notificationapi.GetSubscriptionArgs{
		SubscriptionId: &subscriptionID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading notification subscription", err.Error())
		return
	}
	if sub != nil && sub.Status != nil && *sub.Status == notificationapi.SubscriptionStatusValues.PendingDeletion {
		resp.State.RemoveResource(ctx)
		return
	}

	next, readDiags := notificationUserSettingsFlatten(sub, state)
	resp.Diagnostics.Append(readDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

func (r *notificationSubscriptionUserSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan notificationSubscriptionUserSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, diags := r.write(plan, plan.OptedOut.ValueBool())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete opts the user back in: the service offers no way to remove the setting.
func (r *notificationSubscriptionUserSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state notificationSubscriptionUserSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, diags := r.write(state, notificationUserSettingsOptedOutDefault)
	resp.Diagnostics.Append(diags...)
}

func (r *notificationSubscriptionUserSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	subscriptionID, userID, err := notificationUserSettingsParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subscription_id"), subscriptionID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), userID)...)
}

// write PUTs the setting and builds the new state from the response of the
// write itself; the subscription read that follows a write can still serve the
// old value.
func (r *notificationSubscriptionUserSettingsResource) write(model notificationSubscriptionUserSettingsModel, optedOut bool) (notificationSubscriptionUserSettingsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if r.client == nil {
		diags.AddError("Provider not configured", "NotificationClient is nil; cannot write.")
		return model, diags
	}
	subscriptionID := model.SubscriptionID.ValueString()
	userID, err := uuid.Parse(model.UserID.ValueString())
	if err != nil {
		diags.AddError("Invalid user_id", err.Error())
		return model, diags
	}
	out, err := r.client.NotificationClient.UpdateSubscriptionUserSettings(r.client.Ctx, notificationapi.UpdateSubscriptionUserSettingsArgs{
		SubscriptionId: &subscriptionID,
		UserId:         &userID,
		UserSettings:   &notificationapi.SubscriptionUserSettings{OptedOut: &optedOut},
	})
	if err != nil {
		diags.AddError("Error updating notification subscription user settings", err.Error())
		return model, diags
	}

	result := optedOut
	if out != nil && out.OptedOut != nil {
		result = *out.OptedOut
	}
	return notificationSubscriptionUserSettingsModel{
		ID:             types.StringValue(notificationUserSettingsBuildID(subscriptionID, userID.String())),
		SubscriptionID: model.SubscriptionID,
		UserID:         types.StringValue(userID.String()),
		OptedOut:       types.BoolValue(result),
	}, diags
}

// notificationUserSettingsBuildID joins the two route keys into the resource id.
func notificationUserSettingsBuildID(subscriptionID, userID string) string {
	return subscriptionID + notificationUserSettingsIDSeparator + userID
}

// notificationUserSettingsParseID splits "<subscription_id>/<user_id>".
func notificationUserSettingsParseID(id string) (subscriptionID, userID string, err error) {
	idx := strings.LastIndex(id, notificationUserSettingsIDSeparator)
	if idx <= 0 || idx == len(id)-1 {
		return "", "", fmt.Errorf("expected <subscription_id>/<user_id>, got %q", id)
	}
	subscriptionID, userID = id[:idx], id[idx+1:]
	if !notificationUserSettingsUUIDPattern.MatchString(userID) {
		return "", "", fmt.Errorf("the user id %q in %q is not a GUID", userID, id)
	}
	return subscriptionID, userID, nil
}

// notificationUserSettingsFlatten merges the caller's user settings, as served
// with the subscription, into the prior state. The service returns them only for
// the authenticated identity; a subscription without them cannot be opted out of.
func notificationUserSettingsFlatten(sub *notificationapi.NotificationSubscription, prior notificationSubscriptionUserSettingsModel) (notificationSubscriptionUserSettingsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	next := prior
	if sub != nil && sub.UserSettings != nil && sub.UserSettings.OptedOut != nil {
		next.OptedOut = types.BoolValue(*sub.UserSettings.OptedOut)
		return next, diags
	}
	if prior.OptedOut.IsNull() || prior.OptedOut.IsUnknown() {
		diags.AddError("Subscription has no user settings",
			fmt.Sprintf("subscription %q returned no userSettings: only shared subscriptions that can be opted out of carry them", prior.SubscriptionID.ValueString()))
	}
	return next, diags
}
