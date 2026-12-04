package notification

import (
	"context"
	"fmt"
	"time"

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
)

var (
	_ resource.Resource                = &notificationSettingsResource{}
	_ resource.ResourceWithConfigure   = &notificationSettingsResource{}
	_ resource.ResourceWithImportState = &notificationSettingsResource{}
)

// notificationSettingsID is the fixed id of the organisation-wide singleton.
const notificationSettingsID = "settings"

// notificationSettingsDefaultPreference is what a deleted resource restores: the
// service's own default for the organisation.
var notificationSettingsDefaultPreference = notificationapi.DefaultGroupDeliveryPreferenceValues.EachMember

// The service answers a settings read from replicas that can serve the previous value for a
// second after a write, and can flip back once after a fresh read. A write is therefore settled
// only when this many consecutive reads, notificationSettingsSettleInterval apart, return it.
const (
	notificationSettingsSettleReads    = 3
	notificationSettingsSettleInterval = 500 * time.Millisecond
	notificationSettingsSettleTimeout  = 30 * time.Second
)

// notificationSettingsDeliveryPreferences are the values the service accepts.
func notificationSettingsDeliveryPreferences() []string {
	return []string{
		string(notificationapi.DefaultGroupDeliveryPreferenceValues.NoDelivery),
		string(notificationapi.DefaultGroupDeliveryPreferenceValues.EachMember),
	}
}

// notificationSettingsResource implements betterado_notification_settings.
type notificationSettingsResource struct {
	client *client.AggregatedClient

	// settleInterval and settleTimeout override the defaults above (tests).
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewNotificationSettingsResource returns the framework resource for
// betterado_notification_settings.
func NewNotificationSettingsResource() resource.Resource {
	return &notificationSettingsResource{}
}

// notificationSettingsModel is the Terraform state model.
type notificationSettingsModel struct {
	ID                             types.String `tfsdk:"id"`
	DefaultGroupDeliveryPreference types.String `tfsdk:"default_group_delivery_preference"`
}

func (r *notificationSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_settings"
}

func (r *notificationSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the organisation-wide Azure DevOps notification settings. There is one set per " +
			"organisation: destroying the resource restores the service default (`eachMember`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + notificationSettingsID + "`: the settings are a singleton.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"default_group_delivery_preference": schema.StringAttribute{
				Required: true,
				Description: "How notifications of a group subscription are delivered: `eachMember` sends one to " +
					"every member of the group, `noDelivery` sends none.",
				Validators: []validator.String{stringvalidator.OneOf(notificationSettingsDeliveryPreferences()...)},
			},
		},
	}
}

func (r *notificationSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *notificationSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan notificationSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, plan, &resp.State, &resp.Diagnostics)
}

func (r *notificationSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan notificationSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, plan, &resp.State, &resp.Diagnostics)
}

func (r *notificationSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "NotificationClient is nil; cannot read.")
		return
	}
	settings, err := r.client.NotificationClient.GetSettings(r.client.Ctx, notificationapi.GetSettingsArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification settings", err.Error())
		return
	}
	state, diags := notificationSettingsFlatten(settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete restores the service default: the settings cannot be removed.
func (r *notificationSettingsResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "NotificationClient is nil; cannot delete.")
		return
	}
	preference := notificationSettingsDefaultPreference
	_, err := r.client.NotificationClient.UpdateSettings(r.client.Ctx, notificationapi.UpdateSettingsArgs{
		UpdateParameters: &notificationapi.NotificationAdminSettingsUpdateParameters{
			DefaultGroupDeliveryPreference: &preference,
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error restoring notification settings", err.Error())
		return
	}
	if err := r.waitSettled(ctx, preference); err != nil {
		resp.Diagnostics.AddError("Restored notification settings did not settle", err.Error())
	}
}

func (r *notificationSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != notificationSettingsID {
		resp.Diagnostics.AddError("Invalid import id",
			fmt.Sprintf("the notification settings are a singleton: import them with the id %q, got %q", notificationSettingsID, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), notificationSettingsID)...)
}

// apply PATCHes the settings and sets state from the response of the write: a
// read straight after it can still serve the old value.
func (r *notificationSettingsResource) apply(ctx context.Context, plan notificationSettingsModel, state *tfsdk.State, diags *diag.Diagnostics) {
	if r.client == nil {
		diags.AddError("Provider not configured", "NotificationClient is nil; cannot write.")
		return
	}
	preference := notificationapi.DefaultGroupDeliveryPreference(plan.DefaultGroupDeliveryPreference.ValueString())
	out, err := r.client.NotificationClient.UpdateSettings(r.client.Ctx, notificationapi.UpdateSettingsArgs{
		UpdateParameters: &notificationapi.NotificationAdminSettingsUpdateParameters{
			DefaultGroupDeliveryPreference: &preference,
		},
	})
	if err != nil {
		diags.AddError("Error updating notification settings", err.Error())
		return
	}
	next, flattenDiags := notificationSettingsFlatten(out)
	diags.Append(flattenDiags...)
	if diags.HasError() {
		return
	}
	if err := r.waitSettled(ctx, preference); err != nil {
		diags.AddError("Notification settings did not settle", err.Error())
		return
	}
	diags.Append(state.Set(ctx, &next)...)
}

// waitSettled polls the settings until notificationSettingsSettleReads consecutive reads return
// the written preference. It is bounded and stops with the context.
func (r *notificationSettingsResource) waitSettled(ctx context.Context, want notificationapi.DefaultGroupDeliveryPreference) error {
	interval, timeout := r.settleInterval, r.settleTimeout
	if interval <= 0 {
		interval = notificationSettingsSettleInterval
	}
	if timeout <= 0 {
		timeout = notificationSettingsSettleTimeout
	}
	deadline := time.Now().Add(timeout)
	consecutive := 0
	var last string
	for {
		settings, err := r.client.NotificationClient.GetSettings(r.client.Ctx, notificationapi.GetSettingsArgs{})
		if err != nil {
			return fmt.Errorf("reading the settings after the write: %w", err)
		}
		last = "no preference"
		if settings != nil && settings.DefaultGroupDeliveryPreference != nil {
			last = string(*settings.DefaultGroupDeliveryPreference)
		}
		if last == string(want) {
			consecutive++
			if consecutive >= notificationSettingsSettleReads {
				return nil
			}
		} else {
			consecutive = 0
		}
		if !time.Now().Add(interval).Before(deadline) {
			return fmt.Errorf("the service still reports %q, expected %q, after %s", last, want, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// notificationSettingsFlatten maps the API object to the state model.
func notificationSettingsFlatten(settings *notificationapi.NotificationAdminSettings) (notificationSettingsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if settings == nil || settings.DefaultGroupDeliveryPreference == nil {
		diags.AddError("Incomplete notification settings", "the service returned no defaultGroupDeliveryPreference")
		return notificationSettingsModel{}, diags
	}
	return notificationSettingsModel{
		ID:                             types.StringValue(notificationSettingsID),
		DefaultGroupDeliveryPreference: types.StringValue(string(*settings.DefaultGroupDeliveryPreference)),
	}, diags
}
