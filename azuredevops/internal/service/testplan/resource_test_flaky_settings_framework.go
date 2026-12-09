package testplan

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testflakysettings"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*TestFlakySettingsResource)(nil)
	_ resource.ResourceWithConfigure      = (*TestFlakySettingsResource)(nil)
	_ resource.ResourceWithImportState    = (*TestFlakySettingsResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*TestFlakySettingsResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TestFlakySettingsResource)(nil)
)

// TestFlakySettingsResource is the terraform-plugin-framework implementation of
// betterado_test_flaky_settings: how a project detects and reports flaky tests. A
// project always has these settings, so creating the resource takes them over and
// destroying it puts back what the project had.
type TestFlakySettingsResource struct {
	client *client.AggregatedClient
}

// NewTestFlakySettingsResource returns a new resource.Resource.
func NewTestFlakySettingsResource() resource.Resource {
	return &TestFlakySettingsResource{}
}

func (r *TestFlakySettingsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_flaky_settings"
}

func (r *TestFlakySettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the flaky test settings of an Azure DevOps project. A project always has these settings, so creating the resource adopts them (it records their current values) and destroying it restores the recorded values; a resource that was imported has no recorded values and leaves the settings as they are.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"flaky_detection_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "How flaky tests are detected: `system` (the service decides from test history) or `custom` (a test rerun task decides).",
				Validators: []validator.String{stringvalidator.OneOf(
					testflakysettings.FlakyDetectionTypeSystem, testflakysettings.FlakyDetectionTypeCustom,
				)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"all_pipelines_allowed": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether flaky detection covers every pipeline of the project.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"allowed_pipeline_ids": schema.SetAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.Int64Type,
				Description:   "Definition ids of the pipelines flaky detection covers when `all_pipelines_allowed` is false.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"flaky_in_summary_report": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the test summary report counts flaky tests separately.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"manual_mark_unmark_flaky": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether users may mark and unmark a test as flaky by hand.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"is_flaky_bug_created": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether a bug is created for a test marked flaky. Null when the service does not report it.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"advanced_system_detection_mode": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The advanced system detection mode the service reports, for example `disabled`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *TestFlakySettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig rejects what the service rejects: detection limited to some pipelines
// (all_pipelines_allowed false) needs the pipelines it is limited to, except with custom
// detection, which carries no pipeline list.
func (r *TestFlakySettingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config testFlakySettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.AllPipelinesAllowed.IsNull() || config.AllPipelinesAllowed.IsUnknown() || config.AllPipelinesAllowed.ValueBool() {
		return
	}
	if config.FlakyDetectionType.IsUnknown() || config.AllowedPipelineIDs.IsUnknown() {
		return
	}
	if config.FlakyDetectionType.ValueString() == testflakysettings.FlakyDetectionTypeCustom {
		return
	}
	if config.AllowedPipelineIDs.IsNull() || len(config.AllowedPipelineIDs.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(path.Root("allowed_pipeline_ids"), "Missing allowed pipelines",
			"allowed_pipeline_ids must list at least one pipeline definition id when all_pipelines_allowed is false.")
	}
}

// ModifyPlan reopens the pipeline coverage when the detection type changes: the service
// decides what coverage the new type carries (custom detection has none), so values
// carried over from state would be rejected as inconsistent after apply.
func (r *TestFlakySettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state, config testFlakySettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || plan.FlakyDetectionType.IsUnknown() || plan.FlakyDetectionType.Equal(state.FlakyDetectionType) {
		return
	}
	if config.AllPipelinesAllowed.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("all_pipelines_allowed"), types.BoolUnknown())...)
	}
	if config.AllowedPipelineIDs.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("allowed_pipeline_ids"), types.SetUnknown(types.Int64Type))...)
	}
}

// testFlakySettingsOriginalKey is the private-state key under which Create keeps the
// settings the project had before Terraform managed them, so Delete can put them back.
const testFlakySettingsOriginalKey = "original_settings"

func (r *TestFlakySettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testFlakySettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	diags, wrote := r.createSettings(ctx, &plan, resp.Private)
	resp.Diagnostics.Append(diags...)
	if wrote {
		// Once the settings are written the resource exists, even when the service does
		// not confirm every value: Terraform must track it (it is tainted), so that
		// destroying it restores the original settings. Unknown values are saved as null.
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &plan)...)
	}
}

// createSettings records the project's current settings in private state, writes the
// plan on top of them, waits for the service to report it and fills plan. wrote says
// whether the settings were written, and so whether plan is to be stored on an error.
func (r *TestFlakySettingsResource) createSettings(ctx context.Context, plan *testFlakySettingsModel, private testSingletonPrivateStore) (diag.Diagnostics, bool) {
	var diags diag.Diagnostics
	projectID := plan.ProjectID.ValueString()

	original, err := r.client.TestFlakySettingsClient.GetFlakySettings(ctx, projectID)
	if err != nil {
		diags.AddError("reading the original flaky test settings", err.Error())
		return diags, false
	}
	encoded, err := json.Marshal(original)
	if err != nil {
		diags.AddError("recording the original flaky test settings", err.Error())
		return diags, false
	}
	diags.Append(private.SetKey(ctx, testFlakySettingsOriginalKey, encoded)...)
	if diags.HasError() {
		return diags, false
	}

	plan.ID = types.StringValue(projectID)
	planned, d := testFlakySettingsExpand(ctx, plan)
	diags.Append(d...)
	if diags.HasError() {
		return diags, false
	}
	settled, err := r.write(ctx, projectID, testFlakySettingsMerge(planned, original))
	if settled != nil {
		diags.Append(testFlakySettingsFlatten(ctx, settled, plan)...)
	}
	if err != nil {
		diags.AddError("creating the flaky test settings", err.Error())
		return diags, settled != nil || testSingletonWriteAccepted(err)
	}
	return diags, !diags.HasError()
}

func (r *TestFlakySettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state testFlakySettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	got, err := r.client.TestFlakySettingsClient.GetFlakySettings(ctx, state.ProjectID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading the flaky test settings", err.Error())
		return
	}
	resp.Diagnostics.Append(testFlakySettingsFlatten(ctx, got, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TestFlakySettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state testFlakySettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID

	planned, d := testFlakySettingsExpand(ctx, &plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	settled, err := r.write(ctx, state.ProjectID.ValueString(), planned)
	if settled != nil {
		resp.Diagnostics.Append(testFlakySettingsFlatten(ctx, settled, &plan)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("updating the flaky test settings", err.Error())
		if settled != nil { // record what the service holds, so the next plan shows the difference
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		}
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete puts back the settings the project had when Create took it over (kept in
// private state). A resource that was imported never recorded them: there is nothing
// to restore and the settings stay as they are.
func (r *TestFlakySettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state testFlakySettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, state.ProjectID.ValueString(), req.Private)...)
}

func (r *TestFlakySettingsResource) restore(ctx context.Context, projectID string, private testSingletonPrivateStore) diag.Diagnostics {
	var diags diag.Diagnostics
	encoded, d := private.GetKey(ctx, testFlakySettingsOriginalKey)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if len(encoded) == 0 {
		diags.Append(adoption.NoRecord("flaky test settings of project " + projectID)...)
		return diags
	}
	var original testflakysettings.FlakySettings
	if err := json.Unmarshal(encoded, &original); err != nil {
		diags.AddError("decoding the original flaky test settings", err.Error())
		return diags
	}
	// The service cannot unset the bug setting once it holds a value (it ignores a
	// null): when the project never set it, the nearest thing to restore is false.
	if original.IsFlakyBugCreated == nil {
		current, err := r.client.TestFlakySettingsClient.GetFlakySettings(ctx, projectID)
		if err != nil {
			if !utils.ResponseWasNotFound(err) {
				diags.AddError("reading the flaky test settings before restoring them", err.Error())
			}
			return diags
		}
		if current.IsFlakyBugCreated != nil {
			original.IsFlakyBugCreated = converter.Bool(false)
		}
	}
	if _, err := r.write(ctx, projectID, &original); err != nil && !utils.ResponseWasNotFound(err) {
		diags.AddError("restoring the original flaky test settings", err.Error())
	}
	return diags
}

func (r *TestFlakySettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("importing the flaky test settings", "the import id is the project id")
		return
	}
	got, err := r.client.TestFlakySettingsClient.GetFlakySettings(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("importing the flaky test settings", err.Error())
		return
	}
	model := testFlakySettingsModel{ID: types.StringValue(req.ID), ProjectID: types.StringValue(req.ID)}
	resp.Diagnostics.Append(testFlakySettingsFlatten(ctx, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// write PATCHes the settings, then polls until the service reports the values it
// holds as the ones sent. It returns the last reading with an error when it never does.
func (r *TestFlakySettingsResource) write(ctx context.Context, projectID string, sent *testflakysettings.FlakySettings) (*testflakysettings.FlakySettings, error) {
	if _, err := r.client.TestFlakySettingsClient.UpdateFlakySettings(ctx, projectID, sent); err != nil {
		return nil, err
	}
	return testSingletonSettle(ctx, "flaky test settings",
		func(ctx context.Context) (*testflakysettings.FlakySettings, error) {
			return r.client.TestFlakySettingsClient.GetFlakySettings(ctx, projectID)
		},
		func(got *testflakysettings.FlakySettings) []string { return testFlakySettingsUnapplied(sent, got) })
}
