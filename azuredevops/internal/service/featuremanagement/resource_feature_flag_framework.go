package featuremanagement

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ resource.Resource              = (*FeatureFlagResource)(nil)
	_ resource.ResourceWithConfigure = (*FeatureFlagResource)(nil)

	_ resource.ResourceWithImportState    = (*FeatureFlagResource)(nil)
	_ resource.ResourceWithValidateConfig = (*FeatureFlagResource)(nil)
)

// FeatureFlagResource is the terraform-plugin-framework implementation of
// betterado_feature_flag.
type FeatureFlagResource struct {
	client *client.AggregatedClient
}

// NewFeatureFlagResource returns a new resource.Resource for betterado_feature_flag.
func NewFeatureFlagResource() resource.Resource {
	return &FeatureFlagResource{}
}

// featureFlagModel is the Terraform state model for betterado_feature_flag.
type featureFlagModel struct {
	ID               types.String `tfsdk:"id"`
	FeatureID        types.String `tfsdk:"feature_id"`
	ScopeName        types.String `tfsdk:"scope_name"`
	ScopeValue       types.String `tfsdk:"scope_value"`
	State            types.String `tfsdk:"state"`
	ChangeReason     types.String `tfsdk:"change_reason"`
	ChangeReasonCode types.String `tfsdk:"change_reason_code"`
	Overridden       types.Bool   `tfsdk:"overridden"`
	Reason           types.String `tfsdk:"reason"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *FeatureFlagResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_feature_flag"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *FeatureFlagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the explicit state of an Azure DevOps feature flag (Feature Management) for a project, or for the whole organization when scope_name and scope_value are omitted. Destroying the resource resets the feature to its default (\"undefined\").",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource id: \"<feature_id>/<scope_name>/<scope_value>\" for a project feature, \"<feature_id>\" for the organization-wide state.",
				PlanModifiers: []planmodifier.String{
					ffUseStateForUnknownString(),
				},
			},
			"feature_id": schema.StringAttribute{
				Required:    true,
				Description: "The full contribution id of the feature (e.g. \"ms.vss-work.agile\").",
				PlanModifiers: []planmodifier.String{
					ffRequiresReplace(),
				},
			},
			"scope_name": schema.StringAttribute{
				Optional:    true,
				Description: "The setting scope name. The only named scope is \"project\". Omit together with scope_value to manage the organization-wide state.",
				Validators: []validator.String{
					stringvalidator.OneOf(featureFlagScopeProject),
				},
				PlanModifiers: []planmodifier.String{
					ffRequiresReplace(),
				},
			},
			"scope_value": schema.StringAttribute{
				Optional:    true,
				Description: "The scope value: the project id (UUID) when scope_name is \"project\". Omit together with scope_name to manage the organization-wide state.",
				PlanModifiers: []planmodifier.String{
					ffRequiresReplace(),
				},
			},
			"state": schema.StringAttribute{
				Required:    true,
				Description: "The desired feature state. Must be \"enabled\" or \"disabled\".",
				Validators: []validator.String{
					stateOneOfValidator{},
				},
			},
			"change_reason": schema.StringAttribute{
				Optional:    true,
				Description: "Free-text reason for the change, recorded by the service when the state is set. Not returned by the API, so it is not read back or imported.",
			},
			"change_reason_code": schema.StringAttribute{
				Optional:    true,
				Description: "Short reason code for the change, recorded by the service when the state is set. Not returned by the API, so it is not read back or imported.",
			},
			"overridden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the feature state has been set by an override rule.",
				PlanModifiers: []planmodifier.Bool{
					ffUseStateForUnknownBool(),
				},
			},
			"reason": schema.StringAttribute{
				Computed:    true,
				Description: "Reason the service reports for the feature state (output only).",
			},
		},
	}
}

// ValidateConfig checks the scope_name / scope_value pair at plan time.
func (r *FeatureFlagResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var name, value types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope_name"), &name)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope_value"), &value)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(featureFlagValidateScope(name, value)...)
}

// ImportState imports by "<feature_id>" (organization scope) or
// "<feature_id>/<scope_name>/<scope_value>".
func (r *FeatureFlagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	featureID, scope, err := parseFeatureFlagID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("feature_id"), featureID)...)
	if !scope.isOrganization() {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("scope_name"), scope.Name)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("scope_value"), scope.Value)...)
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *FeatureFlagResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *FeatureFlagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_flag Create: provider client not configured")
		return
	}

	var model featureFlagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(applyFeatureFlag(ctx, r.client.FeatureManagementClient, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *FeatureFlagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_flag Read: provider client not configured")
		return
	}

	var model featureFlagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	readDiags := readFeatureFlag(ctx, r.client.FeatureManagementClient, &model)
	if hasNotFoundDiag(readDiags) {
		// 404 or state == "undefined": remove from Terraform state.
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(readDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *FeatureFlagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_flag Update: provider client not configured")
		return
	}

	var model featureFlagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(applyFeatureFlag(ctx, r.client.FeatureManagementClient, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *FeatureFlagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feature_flag Delete: provider client not configured")
		return
	}

	var model featureFlagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(deleteFeatureFlag(ctx, r.client.FeatureManagementClient, &model)...)
}

// ── Internal helpers (called by CRUD + unit tests) ────────────────────────────

// applyFeatureFlag is the write path of Create and Update: it sets the planned
// state, waits until the service serves that state consistently (reads lag a
// write) and fills the computed attributes from that read.
func applyFeatureFlag(ctx context.Context, fc featuremanagementapi.Client, model *featureFlagModel) diag.Diagnostics {
	var d diag.Diagnostics

	featureID := model.FeatureID.ValueString()
	scope := featureFlagScopeOf(model.ScopeName, model.ScopeValue)
	want := featuremanagementapi.ContributedFeatureEnabledValue(model.State.ValueString())

	state, err := featureFlagSettledWrite(ctx, fc, featureID, scope, want, model.ChangeReason, model.ChangeReasonCode)
	if err != nil {
		var writeErr featureFlagWriteError
		if errors.As(err, &writeErr) {
			d.AddError("Error setting feature flag", fmt.Sprintf("setting feature %q at scope %s failed: %s", featureID, scope, err))
			return d
		}
		d.AddError("Feature flag state not visible after write", err.Error())
		return d
	}
	featureFlagApplyRead(model, state)
	return d
}

// setFeatureFlag writes the planned state without waiting for it to settle:
// SetFeatureState for the organization scope, SetFeatureStateForScope for a
// named scope.
func setFeatureFlag(ctx context.Context, fc featuremanagementapi.Client, model *featureFlagModel) diag.Diagnostics {
	var d diag.Diagnostics

	featureID := model.FeatureID.ValueString()
	scope := featureFlagScopeOf(model.ScopeName, model.ScopeValue)
	enabledValue := featuremanagementapi.ContributedFeatureEnabledValue(model.State.ValueString())

	if err := featureFlagSet(ctx, fc, featureID, scope, enabledValue, model.ChangeReason, model.ChangeReasonCode); err != nil {
		d.AddError(
			"Error setting feature flag",
			fmt.Sprintf("setting feature %q at scope %s failed: %s", featureID, scope, err),
		)
	}
	return d
}

// featureFlagApplyRead copies the server-reported fields onto the model.
func featureFlagApplyRead(model *featureFlagModel, state *featuremanagementapi.ContributedFeatureState) {
	scope := featureFlagScopeOf(model.ScopeName, model.ScopeValue)
	model.ID = types.StringValue(featureFlagID(model.FeatureID.ValueString(), scope))
	model.State = types.StringValue(string(*state.State))

	if state.Overridden != nil {
		model.Overridden = types.BoolValue(*state.Overridden)
	} else {
		model.Overridden = types.BoolValue(false)
	}

	if state.Reason != nil {
		model.Reason = types.StringValue(*state.Reason)
	} else {
		model.Reason = types.StringValue("")
	}
}

// readFeatureFlag reads the feature state at the model's scope and populates
// the model. Returns a diagnostic with summary "NotFound" when the API returns
// 404 or the state is "undefined" (resource no longer managed).
func readFeatureFlag(ctx context.Context, fc featuremanagementapi.Client, model *featureFlagModel) diag.Diagnostics {
	var d diag.Diagnostics

	featureID := model.FeatureID.ValueString()
	scope := featureFlagScopeOf(model.ScopeName, model.ScopeValue)

	state, err := featureFlagGet(ctx, fc, featureID, scope)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			d.AddError("NotFound", fmt.Sprintf("feature flag %q at scope %s not found (404)", featureID, scope))
			return d
		}
		d.AddError(
			"Error reading feature flag",
			fmt.Sprintf("reading feature %q at scope %s failed: %s", featureID, scope, err),
		)
		return d
	}

	if state == nil || state.State == nil || *state.State == featuremanagementapi.ContributedFeatureEnabledValueValues.Undefined {
		d.AddError("NotFound", fmt.Sprintf("feature flag %q at scope %s is undefined (treated as deleted)", featureID, scope))
		return d
	}

	featureFlagApplyRead(model, state)
	return d
}

// deleteFeatureFlag resets the feature state to "undefined" (removes
// management) and waits until the service serves that consistently, so a stale
// node cannot bring the old state back after the resource is gone.
func deleteFeatureFlag(ctx context.Context, fc featuremanagementapi.Client, model *featureFlagModel) diag.Diagnostics {
	var d diag.Diagnostics

	featureID := model.FeatureID.ValueString()
	scope := featureFlagScopeOf(model.ScopeName, model.ScopeValue)

	_, err := featureFlagSettledWrite(ctx, fc, featureID, scope, featuremanagementapi.ContributedFeatureEnabledValueValues.Undefined, types.StringNull(), types.StringNull())
	if err != nil {
		d.AddError(
			"Error deleting feature flag",
			fmt.Sprintf("resetting feature %q at scope %s to undefined failed: %s", featureID, scope, err),
		)
	}
	return d
}

// hasNotFoundDiag returns true if diags contains an error with summary "NotFound".
func hasNotFoundDiag(d diag.Diagnostics) bool {
	for _, diagItem := range d {
		if diagItem.Summary() == "NotFound" {
			return true
		}
	}
	return false
}

// ── Inline validators ─────────────────────────────────────────────────────────

// stateOneOfValidator enforces that the "state" attribute is one of
// "enabled" or "disabled". Avoids a dependency on
// terraform-plugin-framework-validators which is not yet vendored.
type stateOneOfValidator struct{}

func (v stateOneOfValidator) Description(_ context.Context) string {
	return `value must be one of: "enabled", "disabled"`
}

func (v stateOneOfValidator) MarkdownDescription(_ context.Context) string {
	return "value must be one of: `\"enabled\"`, `\"disabled\"`"
}

func (v stateOneOfValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	val := req.ConfigValue
	if val.IsNull() || val.IsUnknown() {
		return
	}
	s := val.ValueString()
	if s != "enabled" && s != "disabled" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid feature state",
			fmt.Sprintf("Expected one of [enabled disabled], got: %q", s),
		)
	}
}

// ── Inline plan modifiers ─────────────────────────────────────────────────────

// ffRequiresReplaceModifier marks a string attribute for replacement when its
// value changes (mirrors stringplanmodifier.RequiresReplace).
type ffRequiresReplaceModifier struct{}

func ffRequiresReplace() planmodifier.String { return ffRequiresReplaceModifier{} }

func (m ffRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m ffRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m ffRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// Creating: there is no prior value to replace. (An optional attribute that
	// is null in state, such as an organization-scope flag, still replaces when
	// it gains a value.)
	if req.State.Raw.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ffUseStateForUnknownStringModifier copies the prior state value when the plan
// value is unknown for a string attribute.
type ffUseStateForUnknownStringModifier struct{}

func ffUseStateForUnknownString() planmodifier.String { return ffUseStateForUnknownStringModifier{} }

func (m ffUseStateForUnknownStringModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m ffUseStateForUnknownStringModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m ffUseStateForUnknownStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ffUseStateForUnknownBoolModifier copies the prior state value when the plan
// value is unknown for a bool attribute.
type ffUseStateForUnknownBoolModifier struct{}

func ffUseStateForUnknownBool() planmodifier.Bool { return ffUseStateForUnknownBoolModifier{} }

func (m ffUseStateForUnknownBoolModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m ffUseStateForUnknownBoolModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m ffUseStateForUnknownBoolModifier) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}
