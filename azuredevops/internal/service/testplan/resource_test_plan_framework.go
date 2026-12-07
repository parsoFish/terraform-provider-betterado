package testplan

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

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
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// tpRequiresReplace marks an attribute for replacement when its value changes.
type tpRequiresReplace struct{}

func (m tpRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m tpRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m tpRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// tpUseStateForUnknown carries the prior state value when the plan is unknown.
type tpUseStateForUnknown struct{}

func (m tpUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m tpUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m tpUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*TestPlanResource)(nil)
	_ resource.ResourceWithConfigure      = (*TestPlanResource)(nil)
	_ resource.ResourceWithImportState    = (*TestPlanResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TestPlanResource)(nil)
)

// TestPlanResource is the terraform-plugin-framework implementation of
// betterado_test_plan.
type TestPlanResource struct {
	client *client.AggregatedClient
}

// NewTestPlanResource returns a new resource.Resource for betterado_test_plan.
func NewTestPlanResource() resource.Resource {
	return &TestPlanResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *TestPlanResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_plan"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *TestPlanResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a test plan. Creating a test plan needs the Basic + Test Plans access level.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					tpUseStateForUnknown{},
				},
			},
			"project_id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					tpRequiresReplace{},
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the test plan.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.RegexMatches(testPlanNonBlankPattern, "must not be only whitespace"),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "The description of the test plan.",
			},
			"area_path": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"iteration_path": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"start_date": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The start date of the plan, an RFC 3339 timestamp.",
				Validators:  []validator.String{testPlanRFC3339Validator{}},
			},
			"end_date": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The end date of the plan, an RFC 3339 timestamp, not before start_date.",
				Validators:  []validator.String{testPlanRFC3339Validator{}},
			},
			"state": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The state of the plan, Active or Inactive. The server sets it when unset.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"owner": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the identity that owns the plan. The server uses the caller when unset.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"build_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the build to be tested.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"build_definition_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the build definition that generates the builds tested by this plan.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"release_definition_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the release definition whose environment deploys the build for automated tests. Set together with release_environment_definition_id.",
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("release_environment_definition_id")),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"release_environment_definition_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the release environment definition within release_definition_id.",
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("release_definition_id")),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"sync_outcome_across_suites": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the outcome of a test is shown the same across every suite of the plan that holds it. Defaults to false on the server.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"root_suite_id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					tpUseStateForUnknown{},
				},
			},
			"root_suite_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the plan's root test suite.",
			},
			"build_definition_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the build definition.",
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision of the plan, incremented by the server on every change.",
			},
			"previous_build_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the build the plan was last associated with before build_id.",
			},
			"updated_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that last updated the plan.",
			},
			"updated_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the plan was last updated, an RFC 3339 timestamp.",
			},
		},
	}
}

// testPlanNonBlankPattern matches a string with at least one non-space character.
var testPlanNonBlankPattern = regexp.MustCompile(`\S`)

// testPlanProjectUUIDPattern matches the project UUID of an import ID.
var testPlanProjectUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ── ValidateConfig ────────────────────────────────────────────────────────────

// ValidateConfig rejects an end_date earlier than start_date when both are
// literal timestamps in configuration.
func (r *TestPlanResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var start, end types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("start_date"), &start)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("end_date"), &end)...)
	if resp.Diagnostics.HasError() || !testPlanKnown(start) || !testPlanKnown(end) {
		return
	}
	s, errStart := time.Parse(time.RFC3339, start.ValueString())
	e, errEnd := time.Parse(time.RFC3339, end.ValueString())
	if errStart != nil || errEnd != nil {
		return // the attribute validators report the malformed value
	}
	if e.Before(s) {
		resp.Diagnostics.AddAttributeError(path.Root("end_date"), "Invalid end_date",
			fmt.Sprintf("end_date %s is before start_date %s.", end.ValueString(), start.ValueString()))
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *TestPlanResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── State model ───────────────────────────────────────────────────────────────

// testPlanModel is the Terraform state model for betterado_test_plan.
type testPlanModel struct {
	ID                             types.String `tfsdk:"id"`
	ProjectID                      types.String `tfsdk:"project_id"`
	Name                           types.String `tfsdk:"name"`
	Description                    types.String `tfsdk:"description"`
	AreaPath                       types.String `tfsdk:"area_path"`
	IterationPath                  types.String `tfsdk:"iteration_path"`
	StartDate                      types.String `tfsdk:"start_date"`
	EndDate                        types.String `tfsdk:"end_date"`
	State                          types.String `tfsdk:"state"`
	Owner                          types.String `tfsdk:"owner"`
	BuildID                        types.Int64  `tfsdk:"build_id"`
	BuildDefinitionID              types.Int64  `tfsdk:"build_definition_id"`
	ReleaseDefinitionID            types.Int64  `tfsdk:"release_definition_id"`
	ReleaseEnvironmentDefinitionID types.Int64  `tfsdk:"release_environment_definition_id"`
	SyncOutcomeAcrossSuites        types.Bool   `tfsdk:"sync_outcome_across_suites"`
	RootSuiteID                    types.String `tfsdk:"root_suite_id"`
	RootSuiteName                  types.String `tfsdk:"root_suite_name"`
	BuildDefinitionName            types.String `tfsdk:"build_definition_name"`
	Revision                       types.Int64  `tfsdk:"revision"`
	PreviousBuildID                types.Int64  `tfsdk:"previous_build_id"`
	UpdatedBy                      types.String `tfsdk:"updated_by"`
	UpdatedDate                    types.String `tfsdk:"updated_date"`
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *TestPlanResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model testPlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	createParams, err := expandTestPlan(&model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid test plan configuration", err.Error())
		return
	}

	created, err := r.client.TestPlanClient.CreateTestPlan(r.client.Ctx, testplan.CreateTestPlanArgs{
		TestPlanCreateParams: createParams,
		Project:              &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating test plan", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating test plan", "the service returned no plan id")
		return
	}

	// State comes from the write's own response, never from a read issued
	// straight after it: the service is eventually consistent.
	flattenTestPlan(&model, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestPlanResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model testPlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test plan ID", err.Error())
		return
	}

	plan, err := r.client.TestPlanClient.GetTestPlanById(r.client.Ctx, testplan.GetTestPlanByIdArgs{
		Project: &projectID,
		PlanId:  &planID,
	})
	if err != nil {
		if testPlanIsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading test plan", err.Error())
		return
	}
	if plan == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	flattenTestPlan(&model, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestPlanResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan testPlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state testPlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	planID, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test plan ID", err.Error())
		return
	}

	updateParams, err := expandTestPlanUpdate(&plan, &state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid test plan configuration", err.Error())
		return
	}

	updated, err := r.client.TestPlanClient.UpdateTestPlan(r.client.Ctx, testplan.UpdateTestPlanArgs{
		TestPlanUpdateParams: updateParams,
		Project:              &projectID,
		PlanId:               &planID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating test plan", err.Error())
		return
	}
	if updated == nil {
		resp.Diagnostics.AddError("Error updating test plan", "the service returned no plan")
		return
	}

	// State comes from the write's own response, never from a read issued
	// straight after it: the service is eventually consistent.
	plan.ID = state.ID
	flattenTestPlan(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TestPlanResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model testPlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test plan ID", err.Error())
		return
	}

	err = r.client.TestPlanClient.DeleteTestPlan(r.client.Ctx, testplan.DeleteTestPlanArgs{
		Project: &projectID,
		PlanId:  &planID,
	})
	if err != nil && !testPlanIsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting test plan", err.Error())
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing plan by "<project_id>/<plan_id>".
func (r *TestPlanResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, planID, err := parseTestPlanImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.Itoa(planID))...)
}

// parseTestPlanImportID splits and validates "<project_id>/<plan_id>".
func parseTestPlanImportID(id string) (projectID string, planID int, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 {
		return "", 0, fmt.Errorf("expected <project_id>/<plan_id>, got %q", id)
	}
	if !testPlanProjectUUIDPattern.MatchString(parts[0]) {
		return "", 0, fmt.Errorf("project_id must be a UUID, got %q", parts[0])
	}
	planID, convErr := strconv.Atoi(parts[1])
	if convErr != nil || planID <= 0 {
		return "", 0, fmt.Errorf("plan_id must be a positive integer, got %q", parts[1])
	}
	return parts[0], planID, nil
}

// isNotFound returns true for 404 HTTP errors from the ADO API.
func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	if wrappedErr, ok := err.(azuredevops.WrappedError); ok {
		if wrappedErr.StatusCode != nil && *wrappedErr.StatusCode == 404 {
			return true
		}
	}
	return false
}
