package notification

import (
	"context"
	"errors"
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
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &notificationSubscriptionUserSettingsResource{}
	_ resource.ResourceWithConfigure   = &notificationSubscriptionUserSettingsResource{}
	_ resource.ResourceWithImportState = &notificationSubscriptionUserSettingsResource{}
)

// notificationUserSettingsIDSeparator joins the subscription id and the user id
// into the resource id and the import address.
const notificationUserSettingsIDSeparator = "/"

// notificationUserSettingsPriorKey is the private-state key that holds the choice the user had
// when the resource adopted it.
const notificationUserSettingsPriorKey = "prior_choice"

// notificationUserSettingsPrior is the adoption record.
type notificationUserSettingsPrior struct {
	OptedOut bool `json:"opted_out"`
}

// errNotificationUserSettingsGone means the user's list no longer holds the subscription.
var errNotificationUserSettingsGone = errors.New("the subscription is not in the user's list")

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
			"notification subscription. The choice always exists, so creating the resource adopts it (the " +
			"current choice is recorded) and destroying the resource puts the recorded choice back. An imported " +
			"resource has no recorded choice: destroying it leaves the choice as it is.",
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
					validate.UUIDStringCanonical(),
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
	resp.Diagnostics.Append(r.create(ctx, req.Plan, resp.Private, &resp.State)...)
}

// create adopts the user's choice: it records the choice the user has now, then writes the plan.
// The write answers the new value, so no step after it can fail before the state is saved.
func (r *notificationSubscriptionUserSettingsResource) create(ctx context.Context, planned tfsdk.Plan, private adoption.Store, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	var plan notificationSubscriptionUserSettingsModel
	diags.Append(planned.Get(ctx, &plan)...)
	if diags.HasError() {
		return diags
	}
	if r.client == nil {
		diags.AddError("Provider not configured", "NotificationClient is nil; cannot write.")
		return diags
	}
	current, err := r.currentChoice(ctx, plan)
	if err != nil {
		diags.AddError("Error reading the notification subscription user settings before adopting them", err.Error())
		return diags
	}
	diags.Append(adoption.Record(ctx, private, notificationUserSettingsPriorKey, notificationUserSettingsPrior{OptedOut: current})...)
	if diags.HasError() {
		return diags
	}
	written, writeDiags := r.write(ctx, plan, plan.OptedOut.ValueBool())
	diags.Append(writeDiags...)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, &written)...)
	return diags
}

// currentChoice reads the choice the user has now from the user's subscription list.
func (r *notificationSubscriptionUserSettingsResource) currentChoice(ctx context.Context, model notificationSubscriptionUserSettingsModel) (bool, error) {
	userID, err := uuid.Parse(model.UserID.ValueString())
	if err != nil {
		return false, fmt.Errorf("invalid user_id: %w", err)
	}
	sub, err := notificationUserSettingsFind(ctx, r.client, model.SubscriptionID.ValueString(), userID)
	if err != nil {
		return false, err
	}
	if sub == nil {
		return false, fmt.Errorf("%w: subscription %q is not served to user %s", errNotificationUserSettingsGone, model.SubscriptionID.ValueString(), userID)
	}
	if sub.UserSettings == nil || sub.UserSettings.OptedOut == nil {
		return false, fmt.Errorf("the service serves no user settings for subscription %q and user %s, so there is no choice to adopt", model.SubscriptionID.ValueString(), userID)
	}
	return *sub.UserSettings.OptedOut, nil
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
	userID, err := uuid.Parse(state.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid user_id", err.Error())
		return
	}

	// A GET of the subscription serves the default view of its user settings, never
	// one user's choice: the per-user view is the subscription list of that user.
	sub, err := notificationUserSettingsFind(ctx, r.client, subscriptionID, userID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification subscription user settings", err.Error())
		return
	}
	if sub == nil {
		// The list of the user does not hold the subscription: it was deleted, or the
		// user no longer receives it, so there is no setting left to manage.
		resp.State.RemoveResource(ctx)
		return
	}
	if sub.Status != nil && *sub.Status == notificationapi.SubscriptionStatusValues.PendingDeletion {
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
	state, diags := r.write(ctx, plan, plan.OptedOut.ValueBool())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the user's choice back to what it was when the resource adopted it. A resource
// without that record (an imported one) leaves the choice as it is.
func (r *notificationSubscriptionUserSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state notificationSubscriptionUserSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, state, req.Private)...)
}

func (r *notificationSubscriptionUserSettingsResource) restore(ctx context.Context, state notificationSubscriptionUserSettingsModel, private adoption.Store) diag.Diagnostics {
	if r.client == nil {
		var diags diag.Diagnostics
		diags.AddError("Provider not configured", "NotificationClient is nil; cannot delete.")
		return diags
	}
	return adoption.Restore(ctx, private, adoption.Plan[notificationUserSettingsPrior]{
		What: "notification subscription user settings (" + state.ID.ValueString() + ")",
		Key:  notificationUserSettingsPriorKey,
		Put: func(_ context.Context, want notificationUserSettingsPrior) error {
			userID, err := uuid.Parse(state.UserID.ValueString())
			if err != nil {
				return fmt.Errorf("invalid user_id: %w", err)
			}
			subscriptionID, optedOut := state.SubscriptionID.ValueString(), want.OptedOut
			_, err = r.client.NotificationClient.UpdateSubscriptionUserSettings(ctx, notificationapi.UpdateSubscriptionUserSettingsArgs{
				SubscriptionId: &subscriptionID,
				UserId:         &userID,
				UserSettings:   &notificationapi.SubscriptionUserSettings{OptedOut: &optedOut},
			})
			return err
		},
		Get: func(context.Context) (notificationUserSettingsPrior, error) {
			choice, err := r.currentChoice(ctx, state)
			return notificationUserSettingsPrior{OptedOut: choice}, err
		},
		Matches: func(want, got notificationUserSettingsPrior) bool { return want == got },
		Gone: func(err error) bool {
			return utils.ResponseWasNotFound(err) || errors.Is(err, errNotificationUserSettingsGone)
		},
	})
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
func (r *notificationSubscriptionUserSettingsResource) write(ctx context.Context, model notificationSubscriptionUserSettingsModel, optedOut bool) (notificationSubscriptionUserSettingsModel, diag.Diagnostics) {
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
	out, err := r.client.NotificationClient.UpdateSubscriptionUserSettings(ctx, notificationapi.UpdateSubscriptionUserSettingsArgs{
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

// notificationUserSettingsFind returns the subscription as the list of one user serves it, which
// carries that user's settings, or nil when the list does not hold it.
func notificationUserSettingsFind(ctx context.Context, c *client.AggregatedClient, subscriptionID string, userID uuid.UUID) (*notificationapi.NotificationSubscription, error) {
	subs, err := c.NotificationClient.ListSubscriptions(ctx, notificationapi.ListSubscriptionsArgs{TargetId: &userID})
	if err != nil {
		return nil, err
	}
	if subs == nil {
		return nil, nil
	}
	for i := range *subs {
		if (*subs)[i].Id != nil && *(*subs)[i].Id == subscriptionID {
			return &(*subs)[i], nil
		}
	}
	return nil, nil
}

// notificationUserSettingsFlatten merges the user settings served with the subscription
// into the prior state. A subscription without them cannot be opted out of.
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
