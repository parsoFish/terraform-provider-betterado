package servicehook

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// subscriptionDiagnosticsPriorKey is the private-state key that holds the switches the
// subscription had when the resource adopted its diagnostics.
const subscriptionDiagnosticsPriorKey = "prior_switches"

// Ensure interface compliance.
var (
	_ resource.Resource                = &servicehookSubscriptionDiagnosticsResource{}
	_ resource.ResourceWithConfigure   = &servicehookSubscriptionDiagnosticsResource{}
	_ resource.ResourceWithImportState = &servicehookSubscriptionDiagnosticsResource{}
)

// servicehookSubscriptionDiagnosticsResource manages the diagnostic settings of
// one service hook subscription (betterado_servicehook_subscription_diagnostics).
// The settings are a singleton of the subscription: destroying the resource puts the
// switches recorded at adoption back rather than deleting anything.
type servicehookSubscriptionDiagnosticsResource struct {
	client *client.AggregatedClient
}

// NewServicehookSubscriptionDiagnosticsResource returns a new framework resource.
func NewServicehookSubscriptionDiagnosticsResource() resource.Resource {
	return &servicehookSubscriptionDiagnosticsResource{}
}

func (r *servicehookSubscriptionDiagnosticsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_subscription_diagnostics"
}

func diagnosticSettingAttribute(what string, writable bool) schema.SingleNestedAttribute {
	enabled := schema.BoolAttribute{
		Optional:            writable,
		Computed:            true,
		MarkdownDescription: "Whether this diagnostic setting is switched on. The service defaults it to `false`.",
	}
	if writable {
		enabled.PlanModifiers = []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	} else {
		enabled.MarkdownDescription = "Whether this diagnostic setting is switched on (read-only)."
	}
	return schema.SingleNestedAttribute{
		Optional:            writable,
		Computed:            true,
		MarkdownDescription: "Diagnostic setting for " + what + ".",
		Attributes: map[string]schema.Attribute{
			"enabled": enabled,
			"start_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When tracing started (RFC 3339), set by the service while the setting is on.",
			},
			"end_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When tracing ends (RFC 3339), set by the service while the setting is on.",
			},
			"max_traced_entries": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The maximum number of result details the service traces.",
			},
			"traced_entries": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The number of entries traced so far or remaining, as reported by the service.",
			},
		},
	}
}

func (r *servicehookSubscriptionDiagnosticsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the diagnostic settings (delivery tracing and evaluation tracing; the delivery results setting is reported read-only) of one Azure DevOps service hook subscription. " +
			"The settings are a singleton of the subscription and always exist, so creating this resource adopts them (the current tracing switches are recorded) and destroying it puts the recorded switches back. " +
			"An imported resource has no recorded switches: destroying it leaves the settings as they are. " +
			"This uses a preview API.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The id of the subscription (same as `subscription_id`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"subscription_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The id (a UUID) of the service hook subscription. Changing it creates a new resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(subscriptionIDPattern, "must be a subscription id (a UUID)"),
				},
			},
			"delivery_results":   diagnosticSettingAttribute("retaining the results of each delivery. The service rejects writes to it for the consumers this provider manages (webhook and storage queue subscriptions; it is always on), so it is read-only", false),
			"delivery_tracing":   diagnosticSettingAttribute("troubleshooting notification delivery", true),
			"evaluation_tracing": diagnosticSettingAttribute("troubleshooting event matching", true),
		},
	}
}

func (r *servicehookSubscriptionDiagnosticsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

func (r *servicehookSubscriptionDiagnosticsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.create(ctx, req.Plan, resp.Private, &resp.State)...)
}

// create adopts the diagnostics: it records the switches the subscription has now, writes the
// plan, and saves state as soon as the service accepted the write so a failed settle cannot lose
// the record.
func (r *servicehookSubscriptionDiagnosticsResource) create(ctx context.Context, planned tfsdk.Plan, private adoption.Store, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	var model subscriptionDiagnosticsModel
	diags.Append(planned.Get(ctx, &model)...)
	if diags.HasError() {
		return diags
	}
	if r.client == nil {
		diags.AddError("Client not configured", "betterado_servicehook_subscription_diagnostics: provider client not configured")
		return diags
	}
	id := model.SubscriptionID.ValueString()
	current, err := r.client.ServiceHooksClient.GetSubscriptionDiagnostics(ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
	if err != nil {
		diags.AddError("Read error", fmt.Sprintf("reading diagnostics of subscription %s before adopting them: %s", id, err))
		return diags
	}
	diags.Append(adoption.Record(ctx, private, subscriptionDiagnosticsPriorKey, diagnosticsPriorOf(current))...)
	if diags.HasError() {
		return diags
	}
	written, writeDiags := r.writeThen(ctx, model, "creating", func() {
		kept := model
		kept.ID = types.StringValue(id)
		diags.Append(adoption.Keep(ctx, state, &kept)...)
	})
	diags.Append(writeDiags...)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, &written)...)
	return diags
}

func (r *servicehookSubscriptionDiagnosticsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model subscriptionDiagnosticsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	written, diags := r.write(ctx, model, "updating")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &written)...)
}

// write sends the configured settings (when there are any) and returns the
// state they produced, built from the write's own response.
func (r *servicehookSubscriptionDiagnosticsResource) write(ctx context.Context, model subscriptionDiagnosticsModel, verb string) (subscriptionDiagnosticsModel, diag.Diagnostics) {
	return r.writeThen(ctx, model, verb, nil)
}

// writeThen is write with a hook that runs as soon as the service has accepted the write, before
// the poll that confirms it.
func (r *servicehookSubscriptionDiagnosticsResource) writeThen(ctx context.Context, model subscriptionDiagnosticsModel, verb string, accepted func()) (subscriptionDiagnosticsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if r.client == nil {
		diags.AddError("Client not configured", "betterado_servicehook_subscription_diagnostics: provider client not configured")
		return model, diags
	}
	id := model.SubscriptionID.ValueString()

	params, d := expandDiagnosticsParameters(ctx, model)
	diags.Append(d...)
	if diags.HasError() {
		return model, diags
	}

	var got *notification.SubscriptionDiagnostics
	if diagnosticsParametersEmpty(params) {
		var err error
		got, err = r.client.ServiceHooksClient.GetSubscriptionDiagnostics(ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
		if err != nil {
			diags.AddError("Read error", fmt.Sprintf("reading diagnostics of subscription %s: %s", id, err))
			return model, diags
		}
	} else {
		var err error
		got, err = putDiagnosticsThen(ctx, r.client.ServiceHooksClient, id, params, accepted)
		if err != nil {
			diags.AddError("Write error", fmt.Sprintf("%s diagnostics of subscription %s: %s", verb, id, err))
			return model, diags
		}
	}
	diags.Append(flattenDiagnostics(id, got, &model)...)
	return model, diags
}

func (r *servicehookSubscriptionDiagnosticsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscription_diagnostics Read: provider client not configured")
		return
	}
	var model subscriptionDiagnosticsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := model.SubscriptionID.ValueString()
	got, err := r.client.ServiceHooksClient.GetSubscriptionDiagnostics(ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading diagnostics of subscription %s: %s", id, err))
		return
	}
	resp.Diagnostics.Append(flattenDiagnostics(id, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts the tracing switches back to what the subscription had when the resource adopted
// its diagnostics. A resource without that record (an imported one) leaves them as they are.
func (r *servicehookSubscriptionDiagnosticsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model subscriptionDiagnosticsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, model.SubscriptionID.ValueString(), req.Private)...)
}

func (r *servicehookSubscriptionDiagnosticsResource) restore(ctx context.Context, id string, private adoption.Store) diag.Diagnostics {
	if r.client == nil {
		var diags diag.Diagnostics
		diags.AddError("Client not configured", "betterado_servicehook_subscription_diagnostics Delete: provider client not configured")
		return diags
	}
	return adoption.Restore(ctx, private, adoption.Plan[diagnosticsPrior]{
		What: "diagnostics of subscription " + id,
		Key:  subscriptionDiagnosticsPriorKey,
		Put: func(ctx context.Context, want diagnosticsPrior) error {
			_, err := putDiagnostics(ctx, r.client.ServiceHooksClient, id, diagnosticsParametersFor(want))
			return err
		},
		Get: func(ctx context.Context) (diagnosticsPrior, error) {
			got, err := r.client.ServiceHooksClient.GetSubscriptionDiagnostics(ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
			if err != nil {
				return diagnosticsPrior{}, err
			}
			return diagnosticsPriorOf(got), nil
		},
		Matches: func(want, got diagnosticsPrior) bool { return want == got },
		Gone:    utils.ResponseWasNotFound,
	})
}

func (r *servicehookSubscriptionDiagnosticsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if !subscriptionIDPattern.MatchString(id) {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("expected a subscription id (a UUID), got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subscription_id"), id)...)
}
