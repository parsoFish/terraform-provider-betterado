package taskagent

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
)

var (
	_ resource.Resource                = (*taskHubLicenseResource)(nil)
	_ resource.ResourceWithConfigure   = (*taskHubLicenseResource)(nil)
	_ resource.ResourceWithImportState = (*taskHubLicenseResource)(nil)
)

// taskHubLicenseResource is the resource for betterado_task_hub_license: the
// licence settings of one pipeline hub of the organisation.
type taskHubLicenseResource struct {
	client         *client.AggregatedClient
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewTaskHubLicenseResource returns the resource for betterado_task_hub_license.
func NewTaskHubLicenseResource() resource.Resource {
	return &taskHubLicenseResource{}
}

func (r *taskHubLicenseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_hub_license"
}

func (r *taskHubLicenseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The id of the resource: the hub name.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"hub_name": schema.StringAttribute{
			Required:      true,
			Description:   "The name of the hub, `build` or `release`. Changing it manages another hub.",
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"purchased_license_count": schema.Int64Attribute{
			Optional:      true,
			Computed:      true,
			Description:   "The number of self-hosted parallel jobs purchased.",
			Validators:    []validator.Int64{int64validator.AtLeast(0)},
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"purchased_hosted_license_count": schema.Int64Attribute{
			Optional:      true,
			Computed:      true,
			Description:   "The number of Microsoft-hosted parallel jobs purchased.",
			Validators:    []validator.Int64{int64validator.AtLeast(0)},
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"hosted_licenses_are_premium": schema.BoolAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "Whether the hosted licences are premium.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
	}
	for name, description := range taskHubLicenseComputedDescriptions {
		if name == "failed_to_reach_all_providers" || name == "has_license_count_ever_updated" {
			attrs[name] = schema.BoolAttribute{Computed: true, Description: description}
			continue
		}
		attrs[name] = schema.Int64Attribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Manages the parallel-job licence settings of a pipeline hub of the organisation. " +
			"The resource is a settings singleton per hub: destroying it removes it from the state and leaves the licence as it is.",
		Attributes: attrs,
	}
}

func (r *taskHubLicenseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = agg
}

func (r *taskHubLicenseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan taskHubLicenseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the task hub licence", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *taskHubLicenseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan taskHubLicenseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error updating the task hub licence", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *taskHubLicenseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state taskHubLicenseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hub := state.HubName.ValueString()
	details, err := r.client.TaskAgentOrgExtrasClient.GetHubLicense(ctx, hub)
	if err != nil {
		if taskagentorgextras.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading the task hub licence", fmt.Sprintf("reading the licence of hub %q: %v", hub, err))
		return
	}
	state = taskHubLicenseFromAPI(hub, details)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete removes the resource from the state: a hub licence cannot be deleted,
// and resetting purchased counts would change what the organisation is billed.
func (r *taskHubLicenseResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *taskHubLicenseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import id", "the import id is the hub name, for example `build`")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("hub_name"), req.ID)...)
}

// write puts the planned licence values over the current licence and returns the
// state read back once the service reflects them.
func (r *taskHubLicenseResource) write(ctx context.Context, plan taskHubLicenseModel) (taskHubLicenseModel, error) {
	hub := plan.HubName.ValueString()
	api := r.client.TaskAgentOrgExtrasClient

	current, err := api.GetHubLicense(ctx, hub)
	if err != nil {
		return taskHubLicenseModel{}, fmt.Errorf("reading the licence of hub %q before the write: %w", hub, err)
	}
	desired := taskHubLicenseOverlay(*current, plan)
	if _, err := api.UpdateHubLicense(ctx, hub, desired); err != nil {
		return taskHubLicenseModel{}, fmt.Errorf("writing the licence of hub %q: %w", hub, err)
	}

	var observed *taskagent.TaskHubLicenseDetails
	err = orgExtrasSettle(ctx, r.settleInterval, r.settleTimeout, func() (bool, string, error) {
		got, err := api.GetHubLicense(ctx, hub)
		if err != nil {
			return false, "", fmt.Errorf("reading the licence of hub %q after the write: %w", hub, err)
		}
		observed = got
		stale := taskHubLicenseStale(desired, got)
		return stale == "", stale, nil
	})
	if err != nil {
		return taskHubLicenseModel{}, err
	}
	return taskHubLicenseFromAPI(hub, observed), nil
}

// taskHubLicenseOverlay returns current with every value the plan knows applied.
func taskHubLicenseOverlay(current taskagent.TaskHubLicenseDetails, plan taskHubLicenseModel) taskagent.TaskHubLicenseDetails {
	if v := plan.PurchasedLicenseCount; !v.IsNull() && !v.IsUnknown() {
		n := int(v.ValueInt64())
		current.PurchasedLicenseCount = &n
	}
	if v := plan.PurchasedHostedLicenseCount; !v.IsNull() && !v.IsUnknown() {
		n := int(v.ValueInt64())
		current.PurchasedHostedLicenseCount = &n
	}
	if v := plan.HostedLicensesArePremium; !v.IsNull() && !v.IsUnknown() {
		b := v.ValueBool()
		current.HostedLicensesArePremium = &b
	}
	return current
}

// taskHubLicenseStale names the written values the read does not reflect yet.
func taskHubLicenseStale(want taskagent.TaskHubLicenseDetails, got *taskagent.TaskHubLicenseDetails) string {
	intDiff := func(name string, w, g *int) string {
		if w == nil || (g != nil && *g == *w) {
			return ""
		}
		if g == nil {
			return fmt.Sprintf("%s is unset, want %d", name, *w)
		}
		return fmt.Sprintf("%s is %d, want %d", name, *g, *w)
	}
	if s := intDiff("purchased_license_count", want.PurchasedLicenseCount, got.PurchasedLicenseCount); s != "" {
		return s
	}
	if s := intDiff("purchased_hosted_license_count", want.PurchasedHostedLicenseCount, got.PurchasedHostedLicenseCount); s != "" {
		return s
	}
	if want.HostedLicensesArePremium != nil && (got.HostedLicensesArePremium == nil || *got.HostedLicensesArePremium != *want.HostedLicensesArePremium) {
		return fmt.Sprintf("hosted_licenses_are_premium is not %t yet", *want.HostedLicensesArePremium)
	}
	return ""
}
