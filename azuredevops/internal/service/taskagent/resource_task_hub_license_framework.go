package taskagent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
)

var (
	_ resource.Resource                = (*taskHubLicenseResource)(nil)
	_ resource.ResourceWithConfigure   = (*taskHubLicenseResource)(nil)
	_ resource.ResourceWithImportState = (*taskHubLicenseResource)(nil)
)

// taskHubLicensePriorKey is the private-state key that holds the licence values the hub had when
// the resource adopted it.
const taskHubLicensePriorKey = "prior_licence"

// taskHubLicensePrior is the adoption record: the three values the resource can write.
type taskHubLicensePrior struct {
	PurchasedLicenseCount       *int  `json:"purchased_license_count,omitempty"`
	PurchasedHostedLicenseCount *int  `json:"purchased_hosted_license_count,omitempty"`
	HostedLicensesArePremium    *bool `json:"hosted_licenses_are_premium,omitempty"`
}

func taskHubLicensePriorOf(d *taskagent.TaskHubLicenseDetails) taskHubLicensePrior {
	if d == nil {
		return taskHubLicensePrior{}
	}
	return taskHubLicensePrior{
		PurchasedLicenseCount:       d.PurchasedLicenseCount,
		PurchasedHostedLicenseCount: d.PurchasedHostedLicenseCount,
		HostedLicensesArePremium:    d.HostedLicensesArePremium,
	}
}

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
			"The licence of a hub always exists, so creating the resource adopts it (the current purchased counts and the premium flag are recorded) and destroying the resource puts the recorded values back. " +
			"An imported resource has no recorded values: destroying it leaves the licence as it is. Changing purchased counts changes what the organisation is billed.",
		Attributes: attrs,
	}
}

func (r *taskHubLicenseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = agg
}

func (r *taskHubLicenseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.create(ctx, req.Plan, resp.Private, &resp.State)...)
}

// create adopts the hub's licence: it records the values the hub has now, writes the plan, and
// saves state as soon as the service accepted the write, before the wait for it to show, so a
// failed wait cannot lose the record.
func (r *taskHubLicenseResource) create(ctx context.Context, planned tfsdk.Plan, private adoption.Store, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	var plan taskHubLicenseModel
	diags.Append(planned.Get(ctx, &plan)...)
	if diags.HasError() {
		return diags
	}
	written, err := r.writeThen(ctx, plan, taskHubLicenseWriteHooks{
		read: func(current *taskagent.TaskHubLicenseDetails) diag.Diagnostics {
			return adoption.Record(ctx, private, taskHubLicensePriorKey, taskHubLicensePriorOf(current))
		},
		accepted: func() {
			kept := plan
			kept.ID = plan.HubName
			diags.Append(adoption.Keep(ctx, state, &kept)...)
		},
	})
	if err != nil {
		diags.AddError("Error creating the task hub licence", err.Error())
		return diags
	}
	if diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, &written)...)
	return diags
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

// Delete puts the licence values back to what the hub had when the resource adopted it. A
// resource without that record (an imported one) leaves the licence as it is.
func (r *taskHubLicenseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state taskHubLicenseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, state, req.Private)...)
}

func (r *taskHubLicenseResource) restore(ctx context.Context, state taskHubLicenseModel, private adoption.Store) diag.Diagnostics {
	hub := state.HubName.ValueString()
	api := r.client.TaskAgentOrgExtrasClient
	return adoption.Restore(ctx, private, adoption.Plan[taskHubLicensePrior]{
		What:     fmt.Sprintf("licence of hub %q", hub),
		Key:      taskHubLicensePriorKey,
		Timeout:  retry.Or(r.settleTimeout, orgExtrasSettleTimeout),
		Interval: r.settleInterval,
		Put: func(ctx context.Context, want taskHubLicensePrior) error {
			current, err := api.GetHubLicense(ctx, hub)
			if err != nil {
				return fmt.Errorf("reading the licence of hub %q before restoring it: %w", hub, err)
			}
			desired := *current
			if want.PurchasedLicenseCount != nil {
				desired.PurchasedLicenseCount = want.PurchasedLicenseCount
			}
			if want.PurchasedHostedLicenseCount != nil {
				desired.PurchasedHostedLicenseCount = want.PurchasedHostedLicenseCount
			}
			if want.HostedLicensesArePremium != nil {
				desired.HostedLicensesArePremium = want.HostedLicensesArePremium
			}
			_, err = api.UpdateHubLicense(ctx, hub, desired)
			return err
		},
		Get: func(ctx context.Context) (taskHubLicensePrior, error) {
			got, err := api.GetHubLicense(ctx, hub)
			if err != nil {
				return taskHubLicensePrior{}, err
			}
			return taskHubLicensePriorOf(got), nil
		},
		Matches: func(want, got taskHubLicensePrior) bool {
			return intPtrEqual(want.PurchasedLicenseCount, got.PurchasedLicenseCount) &&
				intPtrEqual(want.PurchasedHostedLicenseCount, got.PurchasedHostedLicenseCount) &&
				(want.HostedLicensesArePremium == nil || (got.HostedLicensesArePremium != nil && *got.HostedLicensesArePremium == *want.HostedLicensesArePremium))
		},
		Gone: taskHubLicenseGone,
	})
}

// taskHubLicenseGone reports whether err, or an error it wraps, is a 404.
func taskHubLicenseGone(err error) bool {
	for e := err; e != nil; e = errors.Unwrap(e) {
		if taskagentorgextras.IsNotFound(e) {
			return true
		}
	}
	return false
}

// intPtrEqual reports whether got shows want; a nil want is not compared.
func intPtrEqual(want, got *int) bool {
	return want == nil || (got != nil && *got == *want)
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
	return r.writeThen(ctx, plan, taskHubLicenseWriteHooks{})
}

// taskHubLicenseWriteHooks are the points of a write where Create saves what would be lost if a
// later step failed. Both are optional.
type taskHubLicenseWriteHooks struct {
	// read runs with the licence the hub has before the write; an error stops the write.
	read func(current *taskagent.TaskHubLicenseDetails) diag.Diagnostics
	// accepted runs as soon as the service accepted the write, before the wait that can fail.
	accepted func()
}

// writeThen is write with hooks.
func (r *taskHubLicenseResource) writeThen(ctx context.Context, plan taskHubLicenseModel, hooks taskHubLicenseWriteHooks) (taskHubLicenseModel, error) {
	hub := plan.HubName.ValueString()
	api := r.client.TaskAgentOrgExtrasClient

	current, err := api.GetHubLicense(ctx, hub)
	if err != nil {
		return taskHubLicenseModel{}, fmt.Errorf("reading the licence of hub %q before the write: %w", hub, err)
	}
	if hooks.read != nil {
		if d := hooks.read(current); d.HasError() {
			return taskHubLicenseModel{}, fmt.Errorf("recording the licence of hub %q before the write: %s", hub, d.Errors()[0].Detail())
		}
	}
	desired := taskHubLicenseOverlay(*current, plan)
	if _, err := api.UpdateHubLicense(ctx, hub, desired); err != nil {
		return taskHubLicenseModel{}, fmt.Errorf("writing the licence of hub %q: %w", hub, err)
	}
	if hooks.accepted != nil {
		hooks.accepted()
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
