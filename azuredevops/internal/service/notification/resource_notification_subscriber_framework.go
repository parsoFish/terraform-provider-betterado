package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// notificationSubscriberPriorKey is the private-state key under which Create
// records the delivery settings found before Terraform first changed them.
const notificationSubscriberPriorKey = "prior_settings"

// notificationSubscriberIdentityNotFoundKey is the type key the service answers
// (HTTP 400) when the user or group behind a subscriber id does not exist.
const notificationSubscriberIdentityNotFoundKey = "IdentityNotFoundException"

var notificationSubscriberUUIDRegexp = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// notificationSubscriberDeliveryPreferences are the values the service accepts.
func notificationSubscriberDeliveryPreferences() []string {
	v := notificationapi.NotificationSubscriberDeliveryPreferenceValues
	return []string{
		string(v.NoDelivery),
		string(v.PreferredEmailAddress),
		string(v.EachMember),
		string(v.UseDefault),
	}
}

var (
	_ resource.Resource                = &notificationSubscriberResource{}
	_ resource.ResourceWithConfigure   = &notificationSubscriberResource{}
	_ resource.ResourceWithImportState = &notificationSubscriberResource{}
)

// notificationSubscriberResource implements betterado_notification_subscriber:
// the default delivery settings of one user or group.
type notificationSubscriberResource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriberResource returns a new framework resource for betterado_notification_subscriber.
func NewNotificationSubscriberResource() resource.Resource {
	return &notificationSubscriberResource{}
}

type notificationSubscriberModel struct {
	ID                    types.String `tfsdk:"id"`
	SubscriberID          types.String `tfsdk:"subscriber_id"`
	DeliveryPreference    types.String `tfsdk:"delivery_preference"`
	PreferredEmailAddress types.String `tfsdk:"preferred_email_address"`
	Flags                 types.String `tfsdk:"flags"`
}

// notificationSubscriberPrior is what Create saw before it changed anything.
type notificationSubscriberPrior struct {
	DeliveryPreference    string `json:"delivery_preference"`
	PreferredEmailAddress string `json:"preferred_email_address"`
}

func (r *notificationSubscriberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscriber"
}

func (r *notificationSubscriberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the default notification delivery settings of an Azure DevOps user or group " +
			"(a settings singleton keyed by the subscriber id). The subscriber always exists, so creating the " +
			"resource adopts its settings (the current ones are recorded) and destroying the resource puts the " +
			"recorded settings back. An imported resource has no recorded settings: destroying it leaves them as " +
			"they are.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The subscriber id (the same value as `subscriber_id`).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"subscriber_id": schema.StringAttribute{
				Required:    true,
				Description: "The id (GUID) of the user or group (team) whose delivery settings are managed. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"delivery_preference": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "How the subscriber is notified by default: `noDelivery`, `preferredEmailAddress`, " +
					"`eachMember` (groups only) or `useDefault`. When omitted the current value is kept.",
				Validators: []validator.String{
					stringvalidator.OneOf(notificationSubscriberDeliveryPreferences()...),
				},
			},
			"preferred_email_address": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The preferred email address of the subscriber. When omitted the current value is kept.",
			},
			"flags": schema.StringAttribute{
				Computed: true,
				Description: "Capabilities of the subscriber reported by the service, a comma separated list such as " +
					"`deliveryPreferencesEditable, isUser`.",
			},
		},
	}
}

func (r *notificationSubscriberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *notificationSubscriberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !notificationSubscriberUUIDRegexp.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("expected the subscriber id (a GUID), got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subscriber_id"), req.ID)...)
}

func (r *notificationSubscriberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is nil")
		return
	}
	var plan notificationSubscriberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The record is saved before the write and the state as soon as the write is accepted: a
	// failed wait afterwards must not lose the settings found, or the subscriber.
	_, state, err := notificationSubscriberAdopt(ctx, r.client, &plan, notificationSubscriberAdoptHooks{
		recorded: func(prior notificationSubscriberPrior) error {
			resp.Diagnostics.Append(notificationSubscriberStorePrior(ctx, resp.Private, prior)...)
			if resp.Diagnostics.HasError() {
				return fmt.Errorf("recording the existing subscriber settings")
			}
			return nil
		},
		written: func() {
			kept := notificationSubscriberFlatten(nil, plan.SubscriberID.ValueString(), plan)
			kept.DeliveryPreference, kept.PreferredEmailAddress = plan.DeliveryPreference, plan.PreferredEmailAddress
			resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error configuring notification subscriber", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *notificationSubscriberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is nil")
		return
	}
	var state notificationSubscriberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subscriber, err := notificationSubscriberGet(ctx, r.client, state.ID.ValueString())
	if err != nil {
		if notificationSubscriberIsGone(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading notification subscriber", err.Error())
		return
	}
	next := notificationSubscriberFlatten(subscriber, state.ID.ValueString(), state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

func (r *notificationSubscriberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is nil")
		return
	}
	var plan notificationSubscriberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state notificationSubscriberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	next, err := notificationSubscriberUpdate(ctx, r.client, state.ID.ValueString(), plan)
	if err != nil {
		resp.Diagnostics.AddError("Error updating notification subscriber", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

func (r *notificationSubscriberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is nil")
		return
	}
	var state notificationSubscriberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	prior, diags := notificationSubscriberLoadPrior(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if prior == nil {
		resp.Diagnostics.Append(adoption.NoRecord("settings of notification subscriber " + state.ID.ValueString())...)
		return
	}
	if err := notificationSubscriberRestore(ctx, r.client, state, prior); err != nil {
		resp.Diagnostics.AddError("Error restoring notification subscriber settings", err.Error())
	}
}

// notificationSubscriberPrivate is the part of the framework's private state
// the resource uses (implemented by the framework's own type).
type notificationSubscriberPrivate interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func notificationSubscriberStorePrior(ctx context.Context, store notificationSubscriberPrivate, prior notificationSubscriberPrior) diag.Diagnostics {
	raw, err := json.Marshal(prior)
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Error encoding prior notification settings", err.Error())
		return diags
	}
	return store.SetKey(ctx, notificationSubscriberPriorKey, raw)
}

// notificationSubscriberLoadPrior returns the recorded prior settings, or nil
// when none were recorded (an imported subscriber).
func notificationSubscriberLoadPrior(ctx context.Context, store notificationSubscriberPrivate) (*notificationSubscriberPrior, diag.Diagnostics) {
	raw, diags := store.GetKey(ctx, notificationSubscriberPriorKey)
	if diags.HasError() || len(raw) == 0 {
		return nil, diags
	}
	var prior notificationSubscriberPrior
	if err := json.Unmarshal(raw, &prior); err != nil {
		diags.AddError("Error decoding prior notification settings", err.Error())
		return nil, diags
	}
	return &prior, diags
}
