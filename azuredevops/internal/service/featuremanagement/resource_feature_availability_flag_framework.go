package featuremanagement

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
	"github.com/hashicorp/terraform-plugin-framework/types"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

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
			"Flags are defined by the service and cannot be created or deleted: this resource sets the flag's explicit state, " +
			"and destroying it sets the explicit state back to `Undefined`. Writing a flag needs the feature flag management privilege.",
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
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_availability_flag Create: provider client not configured")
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

// Delete hands the flag back to the service: its explicit state becomes Undefined.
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
	_, err := r.patch(ctx, prior, featureAvailabilityStateUndefined)
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error resetting feature flag",
			fmt.Sprintf("Setting feature flag %q back to %s failed: %s", prior.Name.ValueString(), featureAvailabilityStateUndefined, err))
	}
}

// write PATCHes the flag to wantState and returns the state the service reports
// for it once the write is visible.
func (r *FeatureAvailabilityFlagResource) write(ctx context.Context, plan featureAvailabilityFlagResourceModel, wantState string) (featureAvailabilityFlagResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	written, err := r.patch(ctx, plan, wantState)
	if err != nil {
		diags.AddError("Error setting feature flag", fmt.Sprintf("Setting feature flag %q to %s failed: %s", plan.Name.ValueString(), wantState, err))
		return plan, diags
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
