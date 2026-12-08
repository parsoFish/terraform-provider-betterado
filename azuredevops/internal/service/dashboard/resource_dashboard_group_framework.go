package dashboard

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
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardgroup"
)

var (
	_ resource.Resource                = (*DashboardGroupResource)(nil)
	_ resource.ResourceWithConfigure   = (*DashboardGroupResource)(nil)
	_ resource.ResourceWithImportState = (*DashboardGroupResource)(nil)
)

// dashboardGroupPriorKey is the private-state key that holds the names and positions the managed
// dashboards had when the resource adopted the group.
const dashboardGroupPriorKey = "prior_entries"

// dashboardGroupNameMaxLength is the longest dashboard name the service accepts (VS402422).
const dashboardGroupNameMaxLength = 32

func dashboardGroupNameValidators() []validator.String {
	return []validator.String{stringvalidator.LengthBetween(1, dashboardGroupNameMaxLength)}
}

func dashboardGroupIDValidators() []validator.String {
	return []validator.String{
		validate.UUIDStringCanonical(),
	}
}

// DashboardGroupResource is betterado_dashboard_group: the names and positions of the dashboards in
// a team's dashboard group.
type DashboardGroupResource struct {
	client *client.AggregatedClient

	// awaitInterval and awaitTimeout bound the wait for a write to show; tests shorten them.
	awaitInterval time.Duration
	awaitTimeout  time.Duration
}

// NewDashboardGroupResource returns the betterado_dashboard_group resource.
func NewDashboardGroupResource() resource.Resource {
	return &DashboardGroupResource{awaitInterval: dashboardGroupAwaitInterval, awaitTimeout: dashboardGroupAwaitTimeout}
}

func (r *DashboardGroupResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_dashboard_group"
}

func (r *DashboardGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the name and position of the dashboards in the dashboard group of a team. " +
			"The group exists with the team, so creating this resource adopts it (the current name and position of every listed dashboard is recorded) " +
			"and destroying it puts the recorded names and positions back. An imported resource has no recorded values: destroying it leaves the dashboards as they are. " +
			"Dashboards of the team that are not listed in `dashboard_entries` are left as they are. " +
			"Do not set the same dashboard's name or position here and in `betterado_dashboard`: the two would overwrite each other.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of this resource: `<project_id>/<team_id>`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the team belongs to.",
				Validators:  dashboardGroupIDValidators(),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the team that owns the dashboard group.",
				Validators:  dashboardGroupIDValidators(),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"team_dashboard_permission": schema.StringAttribute{
				Computed: true,
				Description: "The permissions of the team over its dashboards, as the service reports them " +
					"(`none`, or a list of `read`, `create`, `edit`, `delete`, `managePermissions`). " +
					"The service does not accept a change to it through the dashboard group, so it is read-only.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"dashboard_entries": schema.ListNestedAttribute{
				Optional: true,
				Computed: true,
				Description: "The dashboards whose name and position this resource sets. Dashboards of the team that are not " +
					"listed are left as they are. When not set, the resource reports every dashboard of the team. " +
					"Give each listed dashboard its own position: the service does not make positions unique.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"dashboard_id": schema.StringAttribute{
							Required:    true,
							Description: "The ID of a dashboard of the team.",
							Validators:  dashboardGroupIDValidators(),
						},
						"name": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "The name of the dashboard, at most 32 characters. When not set, the dashboard keeps its name.",
							Validators:  dashboardGroupNameValidators(),
						},
						"position": schema.Int64Attribute{
							Optional:    true,
							Computed:    true,
							Description: "The position of the dashboard within the group. When not set, the dashboard keeps its position.",
						},
					},
				},
			},
		},
	}
}

func (r *DashboardGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *DashboardGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.create(ctx, req.Plan, resp.Private, &resp.State)...)
}

// create adopts the dashboard group: it records the name and position every listed dashboard has
// now, writes the plan, and saves state as soon as the service accepted the write, before the wait
// for a read to show it, so a failed wait cannot lose the record.
func (r *DashboardGroupResource) create(ctx context.Context, planned tfsdk.Plan, private adoption.Store, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	var plan dashboardGroupResourceModel
	diags.Append(planned.Get(ctx, &plan)...)
	if diags.HasError() {
		return diags
	}
	next, ok := r.applyThen(ctx, plan, &diags, "Creating the dashboard group", dashboardGroupApplyHooks{
		read: func(current *azdodashboard.DashboardGroup, desired []dashboardGroupEntryModel) diag.Diagnostics {
			return adoption.Record(ctx, private, dashboardGroupPriorKey, dashboardGroupPriorOf(current, desired, false))
		},
		accepted: func() {
			kept := plan
			kept.ID = types.StringValue(dashboardGroupID(plan.ProjectID.ValueString(), plan.TeamID.ValueString()))
			diags.Append(adoption.Keep(ctx, state, &kept)...)
		},
	})
	if !ok || diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, &next)...)
	return diags
}

func (r *DashboardGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan dashboardGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Dashboards the configuration starts to manage now are adopted like the first ones: the
	// record is extended with what the group holds for them before the write.
	state, ok := r.applyThen(ctx, plan, &resp.Diagnostics, "Updating the dashboard group", dashboardGroupApplyHooks{
		read: func(current *azdodashboard.DashboardGroup, desired []dashboardGroupEntryModel) diag.Diagnostics {
			return dashboardGroupExtendRecord(ctx, resp.Private, current, desired)
		},
	})
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// apply writes the planned names and positions and returns the state the service shows afterwards.
// It reads the group first and sends it back whole, because the service removes the dashboards a write omits.
func (r *DashboardGroupResource) apply(ctx context.Context, plan dashboardGroupResourceModel, diags *diag.Diagnostics, summary string) (dashboardGroupResourceModel, bool) {
	return r.applyThen(ctx, plan, diags, summary, dashboardGroupApplyHooks{})
}

// dashboardGroupApplyHooks are the points of a write where Create saves what would be lost if a
// later step failed. Both are optional.
type dashboardGroupApplyHooks struct {
	// read runs with the group as it is before the write and the entries the plan manages.
	read func(current *azdodashboard.DashboardGroup, desired []dashboardGroupEntryModel) diag.Diagnostics
	// accepted runs as soon as the service accepted the write, before the wait that can fail.
	accepted func()
}

// applyThen is apply with hooks.
func (r *DashboardGroupResource) applyThen(ctx context.Context, plan dashboardGroupResourceModel, diags *diag.Diagnostics, summary string, hooks dashboardGroupApplyHooks) (dashboardGroupResourceModel, bool) {
	project, team := plan.ProjectID.ValueString(), plan.TeamID.ValueString()
	read := func(ctx context.Context) (*azdodashboard.DashboardGroup, error) {
		return r.client.DashboardGroupClient.GetDashboardGroup(ctx, dashboardgroup.GetDashboardGroupArgs{Project: &project, Team: &team})
	}

	desired, d := dashboardGroupDesired(ctx, plan.DashboardEntries)
	diags.Append(d...)
	if d.HasError() {
		return plan, false
	}

	current, err := read(ctx)
	if err != nil {
		diags.AddError(summary, fmt.Sprintf("reading the dashboard group of team %s: %s", team, err))
		return plan, false
	}

	if hooks.read != nil {
		if d := hooks.read(current, desired); d.HasError() {
			diags.Append(d...)
			return plan, false
		}
	}

	group := current
	if len(desired) > 0 {
		body, wanted, err := dashboardGroupBuildWrite(current, desired)
		if err != nil {
			diags.AddError(summary, err.Error())
			return plan, false
		}
		if _, err := r.client.DashboardGroupClient.ReplaceDashboardGroup(ctx, dashboardgroup.ReplaceDashboardGroupArgs{Group: body, Project: &project, Team: &team}); err != nil {
			diags.AddError(summary, fmt.Sprintf("writing the dashboard group of team %s: %s", team, err))
			return plan, false
		}
		if hooks.accepted != nil {
			hooks.accepted()
		}
		// The write's response omits attributes the read has (the dashboard scope, the team permission), and a read
		// straight after the write can still answer the old values: wait for the read to show what was written.
		group, err = dashboardGroupAwait(ctx, read, wanted, r.awaitInterval, r.awaitTimeout)
		if err != nil {
			diags.AddError(summary, fmt.Sprintf("reading the dashboard group of team %s: %s", team, err))
			return plan, false
		}
	}

	// A planned list is reported back as planned (which dashboards, in which order); only an unset one reports all.
	entries, d := dashboardGroupFlattenEntries(group, dashboardGroupDesiredIDs(desired), plan.DashboardEntries.IsNull() || plan.DashboardEntries.IsUnknown())
	diags.Append(d...)
	if d.HasError() {
		return plan, false
	}

	return dashboardGroupResourceModel{
		ID:                      types.StringValue(dashboardGroupID(project, team)),
		ProjectID:               plan.ProjectID,
		TeamID:                  plan.TeamID,
		TeamDashboardPermission: dashboardGroupPermission(group),
		DashboardEntries:        entries,
	}, true
}

func (r *DashboardGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dashboardGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project, team := state.ProjectID.ValueString(), state.TeamID.ValueString()
	group, err := r.client.DashboardGroupClient.GetDashboardGroup(ctx, dashboardgroup.GetDashboardGroupArgs{Project: &project, Team: &team})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the dashboard group", fmt.Sprintf("reading the dashboard group of team %s: %s", team, err))
		return
	}

	managed, diags := dashboardGroupDesired(ctx, state.DashboardEntries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	entries, diags := dashboardGroupFlattenEntries(group, dashboardGroupDesiredIDs(managed), state.DashboardEntries.IsNull() || state.DashboardEntries.IsUnknown())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state.ID = types.StringValue(dashboardGroupID(project, team))
	state.TeamDashboardPermission = dashboardGroupPermission(group)
	state.DashboardEntries = entries
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the names and positions of the managed dashboards back to what they were when the
// resource adopted the group. A resource without that record (an imported one) leaves them as
// they are.
func (r *DashboardGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dashboardGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, state.ProjectID.ValueString(), state.TeamID.ValueString(), req.Private)...)
}

func (r *DashboardGroupResource) restore(ctx context.Context, project, team string, private adoption.Store) diag.Diagnostics {
	read := func(ctx context.Context) (*azdodashboard.DashboardGroup, error) {
		return r.client.DashboardGroupClient.GetDashboardGroup(ctx, dashboardgroup.GetDashboardGroupArgs{Project: &project, Team: &team})
	}
	return adoption.Restore(ctx, private, adoption.Plan[dashboardGroupPrior]{
		What:     fmt.Sprintf("dashboards of the dashboard group of team %s", team),
		Key:      dashboardGroupPriorKey,
		Timeout:  r.awaitTimeout,
		Interval: r.awaitInterval,
		Put: func(ctx context.Context, want dashboardGroupPrior) error {
			group, err := read(ctx)
			if err != nil {
				return err
			}
			// A dashboard that no longer exists has nothing to restore.
			present := dashboardGroupPriorPresent(want, group)
			if len(present) == 0 {
				return nil
			}
			body, wanted, err := dashboardGroupBuildWrite(group, present)
			if err != nil {
				return err
			}
			if _, err := r.client.DashboardGroupClient.ReplaceDashboardGroup(ctx, dashboardgroup.ReplaceDashboardGroupArgs{Group: body, Project: &project, Team: &team}); err != nil {
				return err
			}
			_, err = dashboardGroupAwait(ctx, read, wanted, r.awaitInterval, r.awaitTimeout)
			return err
		},
		Get: func(ctx context.Context) (dashboardGroupPrior, error) {
			group, err := read(ctx)
			if err != nil {
				return dashboardGroupPrior{}, err
			}
			return dashboardGroupPriorOf(group, nil, true), nil
		},
		Matches: dashboardGroupPriorMatches,
		Gone:    utils.ResponseWasNotFound,
	})
}

func (r *DashboardGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, team, err := dashboardGroupParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), dashboardGroupID(project, team))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), team)...)
}
