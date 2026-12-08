package testplan

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TestResultRetentionSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*TestResultRetentionSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*TestResultRetentionSettingsResource)(nil)
)

// TestResultRetentionSettingsResource is the terraform-plugin-framework implementation
// of betterado_test_result_retention_settings: how long a project keeps its automated
// and manual test results. A project always has these settings, so creating the
// resource takes them over and destroying it puts back what the project had.
type TestResultRetentionSettingsResource struct {
	client *client.AggregatedClient
}

// NewTestResultRetentionSettingsResource returns a new resource.Resource.
func NewTestResultRetentionSettingsResource() resource.Resource {
	return &TestResultRetentionSettingsResource{}
}

func (r *TestResultRetentionSettingsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_result_retention_settings"
}

// testResultRetentionSettingsModel is the state model of the resource and of the data source.
type testResultRetentionSettingsModel struct {
	ID                                types.String `tfsdk:"id"`
	ProjectID                         types.String `tfsdk:"project_id"`
	AutomatedResultsRetentionDuration types.Int64  `tfsdk:"automated_results_retention_duration"`
	ManualResultsRetentionDuration    types.Int64  `tfsdk:"manual_results_retention_duration"`
	LastUpdatedBy                     types.String `tfsdk:"last_updated_by"`
	LastUpdatedDate                   types.String `tfsdk:"last_updated_date"`
}

func (r *TestResultRetentionSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the test result retention settings of an Azure DevOps project. They always exist, so creating the resource adopts them and records the values the project has; destroying it puts the recorded values back. An imported resource has no recorded values, so destroying it leaves the settings as they are.",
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
			"automated_results_retention_duration": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Days to keep automated test results.",
				Validators:    []validator.Int64{int64validator.AtLeast(0)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"manual_results_retention_duration": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Days to keep manual test results.",
				Validators:    []validator.Int64{int64validator.AtLeast(0)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"last_updated_by": schema.StringAttribute{
				Computed:    true,
				Description: "Display name of the identity that last changed the settings.",
			},
			"last_updated_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the settings were last changed (RFC 3339).",
			},
		},
	}
}

func (r *TestResultRetentionSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// testResultRetentionOriginalKey is the private-state key under which Create keeps the
// settings the project had before Terraform managed them, so Delete can put them back.
const testResultRetentionOriginalKey = "original_settings"

func (r *TestResultRetentionSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testResultRetentionSettingsModel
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
// plan, waits for the service to report it and fills plan. wrote says whether the
// settings were written, and so whether plan is to be stored even on an error.
func (r *TestResultRetentionSettingsResource) createSettings(ctx context.Context, plan *testResultRetentionSettingsModel, private testSingletonPrivateStore) (diag.Diagnostics, bool) {
	var diags diag.Diagnostics
	projectID := plan.ProjectID.ValueString()

	// Record what the project has now: destroying the resource puts it back.
	original, err := r.get(ctx, projectID)
	if err != nil {
		diags.AddError("reading the original test result retention settings", err.Error())
		return diags, false
	}
	encoded, err := json.Marshal(original)
	if err != nil {
		diags.AddError("recording the original test result retention settings", err.Error())
		return diags, false
	}
	diags.Append(private.SetKey(ctx, testResultRetentionOriginalKey, encoded)...)
	if diags.HasError() {
		return diags, false
	}

	plan.ID = types.StringValue(projectID)
	settled, err := r.write(ctx, projectID, testResultRetentionBody(plan, original))
	if settled != nil {
		testResultRetentionFlatten(settled, plan)
	}
	if err != nil {
		diags.AddError("creating the test result retention settings", err.Error())
		return diags, settled != nil || testSingletonWriteAccepted(err)
	}
	return diags, true
}

func (r *TestResultRetentionSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state testResultRetentionSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	got, err := r.get(ctx, state.ProjectID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading the test result retention settings", err.Error())
		return
	}
	testResultRetentionFlatten(got, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TestResultRetentionSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state testResultRetentionSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := state.ProjectID.ValueString()
	plan.ID = state.ID

	settled, err := r.write(ctx, projectID, testResultRetentionBody(&plan, nil))
	if settled != nil {
		testResultRetentionFlatten(settled, &plan)
	}
	if err != nil {
		resp.Diagnostics.AddError("updating the test result retention settings", err.Error())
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
func (r *TestResultRetentionSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state testResultRetentionSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, state.ProjectID.ValueString(), req.Private)...)
}

func (r *TestResultRetentionSettingsResource) restore(ctx context.Context, projectID string, private testSingletonPrivateStore) diag.Diagnostics {
	var diags diag.Diagnostics
	encoded, d := private.GetKey(ctx, testResultRetentionOriginalKey)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if len(encoded) == 0 {
		diags.Append(adoption.NoRecord("test result retention settings of project " + projectID)...)
		return diags
	}
	var original test.ResultRetentionSettings
	if err := json.Unmarshal(encoded, &original); err != nil {
		diags.AddError("decoding the original test result retention settings", err.Error())
		return diags
	}

	body := &test.ResultRetentionSettings{
		AutomatedResultsRetentionDuration: original.AutomatedResultsRetentionDuration,
		ManualResultsRetentionDuration:    original.ManualResultsRetentionDuration,
	}
	if _, err := r.write(ctx, projectID, body); err != nil && !utils.ResponseWasNotFound(err) {
		diags.AddError("restoring the original test result retention settings", err.Error())
	}
	return diags
}

func (r *TestResultRetentionSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("importing the test result retention settings", "the import id is the project id")
		return
	}
	got, err := r.get(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("importing the test result retention settings", err.Error())
		return
	}
	model := testResultRetentionSettingsModel{ID: types.StringValue(req.ID), ProjectID: types.StringValue(req.ID)}
	testResultRetentionFlatten(got, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestResultRetentionSettingsResource) get(ctx context.Context, projectID string) (*test.ResultRetentionSettings, error) {
	return r.client.TestClient.GetResultRetentionSettings(ctx, test.GetResultRetentionSettingsArgs{Project: converter.String(projectID)})
}

// write PATCHes the body, then polls until the service reports the values it holds
// as the ones sent. It returns the last reading with an error when it never does.
func (r *TestResultRetentionSettingsResource) write(ctx context.Context, projectID string, sent *test.ResultRetentionSettings) (*test.ResultRetentionSettings, error) {
	if _, err := r.client.TestClient.UpdateResultRetentionSettings(ctx, test.UpdateResultRetentionSettingsArgs{
		Project:           converter.String(projectID),
		RetentionSettings: sent,
	}); err != nil {
		return nil, err
	}
	return testSingletonSettle(ctx, "test result retention settings",
		func(ctx context.Context) (*test.ResultRetentionSettings, error) { return r.get(ctx, projectID) },
		func(got *test.ResultRetentionSettings) []string { return testResultRetentionUnapplied(sent, got) })
}

// testResultRetentionBody is the PATCH body of a plan: each duration the plan fixes,
// and for one it leaves open the value fallback holds (nil: leave it out).
func testResultRetentionBody(plan *testResultRetentionSettingsModel, fallback *test.ResultRetentionSettings) *test.ResultRetentionSettings {
	body := &test.ResultRetentionSettings{}
	if !plan.AutomatedResultsRetentionDuration.IsNull() && !plan.AutomatedResultsRetentionDuration.IsUnknown() {
		body.AutomatedResultsRetentionDuration = converter.Int(int(plan.AutomatedResultsRetentionDuration.ValueInt64()))
	} else if fallback != nil {
		body.AutomatedResultsRetentionDuration = fallback.AutomatedResultsRetentionDuration
	}
	if !plan.ManualResultsRetentionDuration.IsNull() && !plan.ManualResultsRetentionDuration.IsUnknown() {
		body.ManualResultsRetentionDuration = converter.Int(int(plan.ManualResultsRetentionDuration.ValueInt64()))
	} else if fallback != nil {
		body.ManualResultsRetentionDuration = fallback.ManualResultsRetentionDuration
	}
	return body
}

// testResultRetentionUnapplied names the sent values the service does not report yet.
func testResultRetentionUnapplied(sent, got *test.ResultRetentionSettings) []string {
	var pending []string
	if sent.AutomatedResultsRetentionDuration != nil &&
		(got.AutomatedResultsRetentionDuration == nil || *got.AutomatedResultsRetentionDuration != *sent.AutomatedResultsRetentionDuration) {
		pending = append(pending, "automated_results_retention_duration")
	}
	if sent.ManualResultsRetentionDuration != nil &&
		(got.ManualResultsRetentionDuration == nil || *got.ManualResultsRetentionDuration != *sent.ManualResultsRetentionDuration) {
		pending = append(pending, "manual_results_retention_duration")
	}
	return pending
}

// testResultRetentionFlatten maps what the service reports onto the model. A value the
// service does not report is null.
func testResultRetentionFlatten(got *test.ResultRetentionSettings, model *testResultRetentionSettingsModel) {
	model.AutomatedResultsRetentionDuration = types.Int64Null()
	if got.AutomatedResultsRetentionDuration != nil {
		model.AutomatedResultsRetentionDuration = types.Int64Value(int64(*got.AutomatedResultsRetentionDuration))
	}
	model.ManualResultsRetentionDuration = types.Int64Null()
	if got.ManualResultsRetentionDuration != nil {
		model.ManualResultsRetentionDuration = types.Int64Value(int64(*got.ManualResultsRetentionDuration))
	}
	model.LastUpdatedBy = types.StringNull()
	if got.LastUpdatedBy != nil && got.LastUpdatedBy.DisplayName != nil {
		model.LastUpdatedBy = types.StringValue(*got.LastUpdatedBy.DisplayName)
	}
	model.LastUpdatedDate = types.StringNull()
	if got.LastUpdatedDate != nil {
		model.LastUpdatedDate = types.StringValue(got.LastUpdatedDate.Time.UTC().Format(time.RFC3339))
	}
}
