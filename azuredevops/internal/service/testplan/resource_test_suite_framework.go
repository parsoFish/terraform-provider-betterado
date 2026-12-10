package testplan

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*TestSuiteResource)(nil)
	_ resource.ResourceWithConfigure      = (*TestSuiteResource)(nil)
	_ resource.ResourceWithImportState    = (*TestSuiteResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TestSuiteResource)(nil)
)

// TestSuiteResource is the terraform-plugin-framework implementation of
// betterado_test_suite.
type TestSuiteResource struct {
	client *client.AggregatedClient
}

// NewTestSuiteResource returns a new resource.Resource for betterado_test_suite.
func NewTestSuiteResource() resource.Resource {
	return &TestSuiteResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *TestSuiteResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_suite"
}

// ── Schema ────────────────────────────────────────────────────────────────────

// Suite type constants (exposed values in TF schema).
const (
	suiteTypeStatic      = "staticTestSuite"
	suiteTypeDynamic     = "dynamicTestSuite"
	suiteTypeRequirement = "requirementTestSuite"
)

func (r *TestSuiteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a test suite inside a test plan. Creating a test suite needs the Basic + Test Plans access level.",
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
			"plan_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the test plan the suite belongs to.",
				PlanModifiers: []planmodifier.String{
					tpRequiresReplace{},
				},
				Validators: testSuiteNumericIDValidators(),
			},
			"parent_suite_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the suite this suite sits under. Changing it moves the suite in place.",
				Validators:  testSuiteNumericIDValidators(),
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the suite, 1 to 255 characters and not blank.",
				Validators:  testSuiteNameValidators(),
			},
			// suite_type: "staticTestSuite", "dynamicTestSuite", "requirementTestSuite"
			"suite_type": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					tpRequiresReplace{},
				},
				Validators: []validator.String{
					stringvalidator.OneOf(
						suiteTypeStatic,
						suiteTypeDynamic,
						suiteTypeRequirement,
					),
				},
			},
			"query_string": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The work item query of a dynamicTestSuite. Required for that type and rejected for the others.",
			},
			"requirement_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the requirement work item a requirementTestSuite is built from. Required for that type and rejected for the others; changing it replaces the suite.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
			},
			"inherit_default_configurations": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the suite inherits the default configurations of its parent suite.",
			},
			"default_configuration_ids": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the test configurations new test points of the suite use by default.",
				Validators:  testSuiteConfigurationIDsValidators(),
			},
			"default_testers": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the identities assigned as the suite's default testers.",
				Validators:  testSuiteTesterIDsValidators(),
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision of the suite.",
			},
			"last_error": schema.StringAttribute{
				Computed:    true,
				Description: "The last error the service recorded for the suite, for example from populating a dynamic suite.",
			},
			"last_populated_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the suite was last populated, an RFC 3339 timestamp.",
			},
			"last_updated_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that last updated the suite.",
			},
			"last_updated_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the suite was last updated, an RFC 3339 timestamp.",
			},
			"has_children": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the suite has child suites.",
			},
			"children": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The child suites of the suite, ordered by ID.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":         schema.StringAttribute{Computed: true, Description: "The ID of the child suite."},
						"name":       schema.StringAttribute{Computed: true, Description: "The name of the child suite."},
						"suite_type": schema.StringAttribute{Computed: true, Description: "The type of the child suite."},
					},
				},
			},
			"plan_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the plan the suite belongs to.",
			},
			"parent_suite_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the parent suite.",
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *TestSuiteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// testSuiteModel is the Terraform state model for betterado_test_suite.
type testSuiteModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	PlanID        types.String `tfsdk:"plan_id"`
	ParentSuiteID types.String `tfsdk:"parent_suite_id"`
	Name          types.String `tfsdk:"name"`
	SuiteType     types.String `tfsdk:"suite_type"`
	QueryString   types.String `tfsdk:"query_string"`

	RequirementID                types.Int64  `tfsdk:"requirement_id"`
	InheritDefaultConfigurations types.Bool   `tfsdk:"inherit_default_configurations"`
	DefaultConfigurationIDs      types.Set    `tfsdk:"default_configuration_ids"`
	DefaultTesters               types.Set    `tfsdk:"default_testers"`
	Revision                     types.Int64  `tfsdk:"revision"`
	LastError                    types.String `tfsdk:"last_error"`
	LastPopulatedDate            types.String `tfsdk:"last_populated_date"`
	LastUpdatedBy                types.String `tfsdk:"last_updated_by"`
	LastUpdatedDate              types.String `tfsdk:"last_updated_date"`
	HasChildren                  types.Bool   `tfsdk:"has_children"`
	Children                     types.List   `tfsdk:"children"`
	PlanName                     types.String `tfsdk:"plan_name"`
	ParentSuiteName              types.String `tfsdk:"parent_suite_name"`
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *TestSuiteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model testSuiteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := testSuiteParseID("plan_id", model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", err.Error())
		return
	}

	createParams, err := expandTestSuite(&model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid test suite configuration", err.Error())
		return
	}
	created, err := r.client.TestPlanClient.CreateTestSuite(ctx, testplan.CreateTestSuiteArgs{
		TestSuiteCreateParams: createParams,
		Project:               &projectID,
		PlanId:                &planID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating test suite", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating test suite", "the service returned no suite")
		return
	}

	settled, err := testSuiteSettle(ctx, r.client, projectID, planID, *created.Id, &model, created)
	if err != nil {
		resp.Diagnostics.AddError("Error confirming created test suite", err.Error())
		return
	}

	flattenTestSuite(&model, settled)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestSuiteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model testSuiteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := testSuiteParseID("plan_id", model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", err.Error())
		return
	}
	suiteID, err := testSuiteParseID("suite id", model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid suite id", err.Error())
		return
	}

	suite, err := testSuiteFetch(ctx, r.client, projectID, planID, suiteID)
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading test suite", err.Error())
		return
	}
	if suite == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	flattenTestSuite(&model, suite)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TestSuiteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan testSuiteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state testSuiteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	planID, err := testSuiteParseID("plan_id", plan.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", err.Error())
		return
	}
	suiteID, err := testSuiteParseID("suite id", state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid suite id", err.Error())
		return
	}

	updateParams, err := expandTestSuiteUpdate(&plan, &state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid test suite configuration", err.Error())
		return
	}
	updated, err := r.client.TestPlanClient.UpdateTestSuite(ctx, testplan.UpdateTestSuiteArgs{
		TestSuiteUpdateParams: updateParams,
		Project:               &projectID,
		PlanId:                &planID,
		SuiteId:               &suiteID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating test suite", err.Error())
		return
	}
	if updated == nil {
		resp.Diagnostics.AddError("Error updating test suite", "the service returned no suite")
		return
	}

	plan.ID = state.ID
	settled, err := testSuiteSettle(ctx, r.client, projectID, planID, suiteID, &plan, updated)
	if err != nil {
		resp.Diagnostics.AddError("Error confirming updated test suite", err.Error())
		return
	}

	flattenTestSuite(&plan, settled)
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TestSuiteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model testSuiteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := testSuiteParseID("plan_id", model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", err.Error())
		return
	}
	suiteID, err := testSuiteParseID("suite id", model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid suite id", err.Error())
		return
	}

	err = r.client.TestPlanClient.DeleteTestSuite(ctx, testplan.DeleteTestSuiteArgs{
		Project: &projectID,
		PlanId:  &planID,
		SuiteId: &suiteID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error deleting test suite", err.Error())
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing suite by "<project_id>/<plan_id>/<suite_id>".
func (r *TestSuiteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, planID, suiteID, err := parseTestSuiteImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("plan_id"), strconv.Itoa(planID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.Itoa(suiteID))...)
}

// parseTestSuiteImportID splits and validates "<project_id>/<plan_id>/<suite_id>".
func parseTestSuiteImportID(id string) (projectID string, planID, suiteID int, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return "", 0, 0, fmt.Errorf("expected <project_id>/<plan_id>/<suite_id>, got %q", id)
	}
	if !testSuiteUUIDPattern.MatchString(parts[0]) {
		return "", 0, 0, fmt.Errorf("project_id must be a UUID, got %q", parts[0])
	}
	if planID, err = testSuiteParseID("plan_id", parts[1]); err != nil {
		return "", 0, 0, err
	}
	if suiteID, err = testSuiteParseID("suite_id", parts[2]); err != nil {
		return "", 0, 0, err
	}
	return parts[0], planID, suiteID, nil
}
