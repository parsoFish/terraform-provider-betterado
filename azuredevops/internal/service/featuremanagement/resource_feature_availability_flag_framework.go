package featuremanagement

import (
	"context"
	"fmt"
	"strings"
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
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// featureAvailabilityFlagPriorKey is the private-state key that holds the explicit state the flag
// had when the resource adopted it.
const featureAvailabilityFlagPriorKey = "prior_state"

// featureAvailabilityFlagPrior is the adoption record.
type featureAvailabilityFlagPrior struct {
	ExplicitState string `json:"explicit_state"`
}

// Compile-time interface checks.
var (
	_ resource.Resource                = (*FeatureAvailabilityFlagResource)(nil)
	_ resource.ResourceWithConfigure   = (*FeatureAvailabilityFlagResource)(nil)
	_ resource.ResourceWithImportState = (*FeatureAvailabilityFlagResource)(nil)
)

// FeatureAvailabilityFlagResource is the terraform-plugin-framework
// implementation of betterado_feature_availability_flag: the explicit state of
// one Azure DevOps service feature flag (FeatureFlags/{name}).
type FeatureAvailabilityFlagResource struct {
	client         *client.AggregatedClient
	settleTimeout  time.Duration
	settleInterval time.Duration
}

// NewFeatureAvailabilityFlagResource returns a new resource.Resource for
// betterado_feature_availability_flag.
func NewFeatureAvailabilityFlagResource() resource.Resource {
	return &FeatureAvailabilityFlagResource{
		settleTimeout:  featureAvailabilityFlagSettleTimeout,
		settleInterval: featureAvailabilityFlagSettleInterval,
	}
}

// featureAvailabilityFlagResourceModel is the state model of
// betterado_feature_availability_flag.
type featureAvailabilityFlagResourceModel struct {
	ID                        types.String `tfsdk:"id"`
	Name                      types.String `tfsdk:"name"`
	ExplicitState             types.String `tfsdk:"explicit_state"`
	EffectiveState            types.String `tfsdk:"effective_state"`
	Description               types.String `tfsdk:"description"`
	UserEmail                 types.String `tfsdk:"user_email"`
	SetAtApplicationLevelAlso types.Bool   `tfsdk:"set_at_application_level_also"`
}

func (r *FeatureAvailabilityFlagResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_feature_availability_flag"
}

func (r *FeatureAvailabilityFlagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the explicit state of an Azure DevOps service feature availability flag (`_apis/FeatureFlags/{name}`). " +
			"Flags are defined by the service and cannot be created or deleted, so creating this resource adopts the flag (its current explicit state is recorded) and destroying it puts the recorded explicit state back. " +
			"An imported resource has no recorded state: destroying it leaves the flag as it is. Writing a flag needs the feature flag management privilege.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The flag name.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name of the feature flag, for example `Packaging.Feed.NewArtifactsWeb`. Changing it forces a new resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"explicit_state": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The explicit state to set: `On`, `Off` or `Undefined` (the service decides). The values are case sensitive.",
				Validators:          []validator.String{featureAvailabilityFlagStateValidator()},
			},
			"effective_state": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The state the service evaluates the flag to (`On` or `Off`).",
			},
			"description": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The description of the flag, as supplied by the service.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"user_email": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Read and set the flag for the user with this e-mail address instead of the whole organization. Changing it forces a new resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"set_at_application_level_also": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Also set the flag at application level when writing it. This is a write-time option: the service does not return it, so it is kept as configured.",
			},
		},
	}
}

func (r *FeatureAvailabilityFlagResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *FeatureAvailabilityFlagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import id", "The import id is the feature flag name, for example Packaging.Feed.NewArtifactsWeb.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}

func (r *FeatureAvailabilityFlagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.create(ctx, req.Plan, resp.Private, &resp.State)...)
}

// create adopts the flag: it records the explicit state the flag has now, writes the plan, and
// saves state as soon as the service accepted the write, before the wait for it to show, so a
// failed wait cannot lose the record.
func (r *FeatureAvailabilityFlagResource) create(ctx context.Context, planned tfsdk.Plan, private adoption.Store, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	if r.client == nil {
		diags.AddError("Client not configured", "betterado_feature_availability_flag Create: provider client not configured")
		return diags
	}
	var plan featureAvailabilityFlagResourceModel
	diags.Append(planned.Get(ctx, &plan)...)
	if diags.HasError() {
		return diags
	}
	current, err := featureAvailabilityFlagGet(ctx, r.client.FeatureAvailabilityClient, featureAvailabilityResourceLookup(plan))
	if err != nil {
		diags.AddError("Error reading feature flag before adopting it", fmt.Sprintf("Reading feature flag %q failed: %s", plan.Name.ValueString(), err))
		return diags
	}
	view, err := featureAvailabilityFlagFromAPI(current)
	if err != nil {
		diags.AddError("Error reading feature flag before adopting it", fmt.Sprintf("Reading feature flag %q: %s", plan.Name.ValueString(), err))
		return diags
	}
	prior := featureAvailabilityFlagPrior{ExplicitState: view.ExplicitState}
	if prior.ExplicitState == "" {
		prior.ExplicitState = featureAvailabilityStateUndefined
	}
	diags.Append(adoption.Record(ctx, private, featureAvailabilityFlagPriorKey, prior)...)
	if diags.HasError() {
		return diags
	}
	written, writeDiags := r.writeThen(ctx, plan, plan.ExplicitState.ValueString(), func() {
		kept := plan
		kept.ID = plan.Name
		diags.Append(adoption.Keep(ctx, state, &kept)...)
	})
	diags.Append(writeDiags...)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, &written)...)
	return diags
}

func (r *FeatureAvailabilityFlagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_availability_flag Read: provider client not configured")
		return
	}
	var prior featureAvailabilityFlagResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	flag, err := featureAvailabilityFlagGet(ctx, r.client.FeatureAvailabilityClient, featureAvailabilityResourceLookup(prior))
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading feature flag", fmt.Sprintf("Reading feature flag %q failed: %s", prior.Name.ValueString(), err))
		return
	}
	view, err := featureAvailabilityFlagFromAPI(flag)
	if err != nil {
		resp.Diagnostics.AddError("Error reading feature flag", fmt.Sprintf("Reading feature flag %q: %s", prior.Name.ValueString(), err))
		return
	}
	next := featureAvailabilityFlagApplyView(prior, view)
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

func (r *FeatureAvailabilityFlagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_availability_flag Update: provider client not configured")
		return
	}
	var plan featureAvailabilityFlagResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, diags := r.write(ctx, plan, plan.ExplicitState.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the flag back to the explicit state recorded when the resource adopted it. A
// resource without that record (an imported one) leaves the flag as it is.
func (r *FeatureAvailabilityFlagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_availability_flag Delete: provider client not configured")
		return
	}
	var prior featureAvailabilityFlagResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, prior, req.Private)...)
}

func (r *FeatureAvailabilityFlagResource) restore(ctx context.Context, m featureAvailabilityFlagResourceModel, private adoption.Store) diag.Diagnostics {
	return adoption.Restore(ctx, private, adoption.Plan[featureAvailabilityFlagPrior]{
		What:     fmt.Sprintf("explicit state of feature flag %q", m.Name.ValueString()),
		Key:      featureAvailabilityFlagPriorKey,
		Timeout:  r.settleTimeout,
		Interval: r.settleInterval,
		Put: func(ctx context.Context, want featureAvailabilityFlagPrior) error {
			_, err := r.patch(ctx, m, want.ExplicitState)
			return err
		},
		Get: func(ctx context.Context) (featureAvailabilityFlagPrior, error) {
			flag, err := featureAvailabilityFlagGet(ctx, r.client.FeatureAvailabilityClient, featureAvailabilityResourceLookup(m))
			if err != nil {
				return featureAvailabilityFlagPrior{}, err
			}
			view, err := featureAvailabilityFlagFromAPI(flag)
			if err != nil {
				return featureAvailabilityFlagPrior{}, err
			}
			return featureAvailabilityFlagPrior{ExplicitState: view.ExplicitState}, nil
		},
		Matches: func(want, got featureAvailabilityFlagPrior) bool {
			return strings.EqualFold(want.ExplicitState, got.ExplicitState)
		},
		Gone: utils.ResponseWasNotFound,
	})
}

// write PATCHes the flag to wantState and returns the state the service reports
// for it once the write is visible.
func (r *FeatureAvailabilityFlagResource) write(ctx context.Context, plan featureAvailabilityFlagResourceModel, wantState string) (featureAvailabilityFlagResourceModel, diag.Diagnostics) {
	return r.writeThen(ctx, plan, wantState, nil)
}

// writeThen is write with a hook that runs as soon as the service has accepted the write, before
// the wait for the read to show it.
func (r *FeatureAvailabilityFlagResource) writeThen(ctx context.Context, plan featureAvailabilityFlagResourceModel, wantState string, accepted func()) (featureAvailabilityFlagResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	written, err := r.patch(ctx, plan, wantState)
	if err != nil {
		diags.AddError("Error setting feature flag", fmt.Sprintf("Setting feature flag %q to %s failed: %s", plan.Name.ValueString(), wantState, err))
		return plan, diags
	}
	if accepted != nil {
		accepted()
	}
	view, err := featureAvailabilityFlagSettle(ctx, r.client.FeatureAvailabilityClient, featureAvailabilityResourceLookup(plan), written, wantState, r.settleTimeout, r.settleInterval)
	if err != nil {
		diags.AddError("Error confirming feature flag state", err.Error())
		return plan, diags
	}
	return featureAvailabilityFlagApplyView(plan, view), diags
}

func (r *FeatureAvailabilityFlagResource) patch(ctx context.Context, m featureAvailabilityFlagResourceModel, state string) (*featureavailabilityapi.FeatureFlag, error) {
	name := m.Name.ValueString()
	args := featureavailabilityapi.UpdateFeatureFlagArgs{
		Name:  &name,
		State: &featureavailabilityapi.FeatureFlagPatch{State: &state},
	}
	if !m.UserEmail.IsNull() && !m.UserEmail.IsUnknown() {
		email := m.UserEmail.ValueString()
		args.UserEmail = &email
	}
	if !m.SetAtApplicationLevelAlso.IsNull() && !m.SetAtApplicationLevelAlso.IsUnknown() {
		also := m.SetAtApplicationLevelAlso.ValueBool()
		args.SetAtApplicationLevelAlso = &also
	}
	return r.client.FeatureAvailabilityClient.UpdateFeatureFlag(ctx, args)
}

func featureAvailabilityResourceLookup(m featureAvailabilityFlagResourceModel) featureAvailabilityFlagLookup {
	return featureAvailabilityFlagLookup{Name: m.Name.ValueString(), UserEmail: m.UserEmail.ValueString()}
}

// featureAvailabilityFlagApplyView returns a copy of m carrying the values the
// service reported.
func featureAvailabilityFlagApplyView(m featureAvailabilityFlagResourceModel, v featureAvailabilityFlagView) featureAvailabilityFlagResourceModel {
	next := m
	next.ID = m.Name
	next.ExplicitState = types.StringValue(v.ExplicitState)
	next.EffectiveState = types.StringValue(v.EffectiveState)
	next.Description = types.StringValue(v.Description)
	return next
}
