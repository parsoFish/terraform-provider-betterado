package notification

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ resource.Resource                = &notificationSubscriptionDiagnosticsResource{}
	_ resource.ResourceWithConfigure   = &notificationSubscriptionDiagnosticsResource{}
	_ resource.ResourceWithImportState = &notificationSubscriptionDiagnosticsResource{}
)

// notificationSubscriptionDiagnosticsResource implements
// betterado_notification_subscription_diagnostics: the per-subscription tracing
// switches (GET/PUT _apis/notification/subscriptions/{subscriptionId}/diagnostics).
type notificationSubscriptionDiagnosticsResource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriptionDiagnosticsResource returns the framework resource
// for betterado_notification_subscription_diagnostics.
func NewNotificationSubscriptionDiagnosticsResource() resource.Resource {
	return &notificationSubscriptionDiagnosticsResource{}
}

func (r *notificationSubscriptionDiagnosticsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscription_diagnostics"
}

// notifDiagResourceTracingAttrs returns the six attributes of one tracing block.
func notifDiagResourceTracingAttrs(prefix, what string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		prefix + "_enabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Description: "Whether " + what + " is enabled. Left unset, the value the service holds is kept.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
		prefix + "_start_date": schema.StringAttribute{
			Computed:    true,
			Description: "When " + what + " started (RFC 3339), if the service reports it.",
		},
		prefix + "_end_date": schema.StringAttribute{
			Computed:    true,
			Description: "When " + what + " stops (RFC 3339), if the service reports it.",
		},
		prefix + "_max_traced_entries": schema.Int64Attribute{
			Computed:    true,
			Description: "The maximum number of entries traced for " + what + ".",
		},
		prefix + "_traced_entries": schema.Int64Attribute{
			Computed:    true,
			Description: "The number of entries traced so far for " + what + ".",
		},
	}
}

func (r *notificationSubscriptionDiagnosticsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The subscription id; the diagnostics settings are keyed by it.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"subscription_id": schema.StringAttribute{
			Required:      true,
			Description:   "The id of the notification subscription the diagnostics settings belong to. Changing it forces a new resource.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
		},
	}
	for prefix, what := range map[string]string{
		"delivery_results":   "retaining delivery results (used by Service Hooks subscriptions)",
		"delivery_tracing":   "tracing of notification delivery",
		"evaluation_tracing": "tracing of event matching",
	} {
		for k, v := range notifDiagResourceTracingAttrs(prefix, what) {
			attrs[k] = v
		}
	}
	resp.Schema = schema.Schema{
		Description: "Manages the diagnostics (tracing) settings of one Azure DevOps notification subscription. " +
			"The settings exist for as long as the subscription does: creating this resource adopts them, " +
			"and destroying it switches off the tracing blocks that are on. Delivery results exist only for Service Hooks subscriptions: the service rejects that switch on any other subscription, so leave `delivery_results_enabled` unset there.",
		Attributes: attrs,
	}
}

func (r *notificationSubscriptionDiagnosticsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// apply writes the planned switches and returns the service's own answer to the
// write, so state is never built from a read issued straight after it (the
// service is eventually consistent). prior is the state before an update (nil on
// create); a switch equal to it is not re-sent. With nothing to write, the
// current settings are read instead.
func (r *notificationSubscriptionDiagnosticsResource) apply(ctx context.Context, m, prior *notifDiagModel) error {
	id := m.SubscriptionID.ValueString()
	params := notifDiagExpandUpdate(m, prior)
	var (
		diag *notificationapi.SubscriptionDiagnostics
		err  error
	)
	if params == nil {
		diag, err = r.client.NotificationClient.GetSubscriptionDiagnostics(ctx, notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
	} else {
		diag, err = r.client.NotificationClient.UpdateSubscriptionDiagnostics(ctx, notificationapi.UpdateSubscriptionDiagnosticsArgs{
			SubscriptionId:   &id,
			UpdateParameters: params,
		})
	}
	if err != nil {
		return err
	}
	notifDiagFlatten(id, diag, m)
	return nil
}

func (r *notificationSubscriptionDiagnosticsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m notifDiagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &m, nil); err != nil {
		resp.Diagnostics.AddError("Error creating notification subscription diagnostics", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *notificationSubscriptionDiagnosticsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m notifDiagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.SubscriptionID.ValueString()
	diag, err := r.client.NotificationClient.GetSubscriptionDiagnostics(ctx, notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading notification subscription diagnostics", err.Error())
		return
	}
	notifDiagFlatten(id, diag, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *notificationSubscriptionDiagnosticsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m notifDiagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var prior notifDiagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &m, &prior); err != nil {
		resp.Diagnostics.AddError("Error updating notification subscription diagnostics", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete switches off the tracing blocks that are on. A subscription that is
// already gone is not an error.
func (r *notificationSubscriptionDiagnosticsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m notifDiagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	params := notifDiagDisableEnabled(&m)
	if params == nil {
		return
	}
	id := m.SubscriptionID.ValueString()
	_, err := r.client.NotificationClient.UpdateSubscriptionDiagnostics(ctx, notificationapi.UpdateSubscriptionDiagnosticsArgs{
		SubscriptionId:   &id,
		UpdateParameters: params,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error disabling notification subscription diagnostics", err.Error())
	}
}

// ImportState accepts the subscription id.
func (r *notificationSubscriptionDiagnosticsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import id", "the import id is the notification subscription id and must not be empty")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subscription_id"), req.ID)...)
}
