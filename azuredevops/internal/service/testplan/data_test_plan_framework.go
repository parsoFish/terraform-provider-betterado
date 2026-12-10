package testplan

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestPlanDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestPlanDataSource)(nil)
)

// TestPlanDataSource is the terraform-plugin-framework implementation of the
// betterado_test_plan data source.
type TestPlanDataSource struct {
	client *client.AggregatedClient
}

// NewTestPlanDataSource returns a new datasource.DataSource for betterado_test_plan.
func NewTestPlanDataSource() datasource.DataSource {
	return &TestPlanDataSource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *TestPlanDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_plan"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *TestPlanDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"project_id": schema.StringAttribute{
				Required: true,
			},
			"plan_id": schema.StringAttribute{
				Required: true,
			},
			"name": schema.StringAttribute{
				Computed: true,
			},
			"area_path": schema.StringAttribute{
				Computed: true,
			},
			"iteration_path": schema.StringAttribute{
				Computed: true,
			},
			"start_date": schema.StringAttribute{
				Computed: true,
			},
			"end_date": schema.StringAttribute{
				Computed: true,
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the test plan.",
			},
			"state": schema.StringAttribute{
				Computed:    true,
				Description: "The state of the plan, Active or Inactive.",
			},
			"owner": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that owns the plan.",
			},
			"build_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the build to be tested.",
			},
			"build_definition_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the build definition that generates the builds tested by this plan.",
			},
			"build_definition_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the build definition.",
			},
			"release_definition_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the release definition whose environment deploys the build for automated tests.",
			},
			"release_environment_definition_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the release environment definition.",
			},
			"sync_outcome_across_suites": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the outcome of a test is shown the same across every suite of the plan that holds it.",
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision of the plan.",
			},
			"previous_build_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the build the plan was last associated with before build_id.",
			},
			"root_suite_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the plan's root test suite.",
			},
			"root_suite_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the plan's root test suite.",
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

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *TestPlanDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.client = agg
}

// ── State model ───────────────────────────────────────────────────────────────

// testPlanDataModel is the Terraform state model for the betterado_test_plan data source.
type testPlanDataModel struct {
	ID                             types.String `tfsdk:"id"`
	ProjectID                      types.String `tfsdk:"project_id"`
	PlanID                         types.String `tfsdk:"plan_id"`
	Name                           types.String `tfsdk:"name"`
	AreaPath                       types.String `tfsdk:"area_path"`
	IterationPath                  types.String `tfsdk:"iteration_path"`
	StartDate                      types.String `tfsdk:"start_date"`
	EndDate                        types.String `tfsdk:"end_date"`
	Description                    types.String `tfsdk:"description"`
	State                          types.String `tfsdk:"state"`
	Owner                          types.String `tfsdk:"owner"`
	BuildID                        types.Int64  `tfsdk:"build_id"`
	BuildDefinitionID              types.Int64  `tfsdk:"build_definition_id"`
	BuildDefinitionName            types.String `tfsdk:"build_definition_name"`
	ReleaseDefinitionID            types.Int64  `tfsdk:"release_definition_id"`
	ReleaseEnvironmentDefinitionID types.Int64  `tfsdk:"release_environment_definition_id"`
	SyncOutcomeAcrossSuites        types.Bool   `tfsdk:"sync_outcome_across_suites"`
	Revision                       types.Int64  `tfsdk:"revision"`
	PreviousBuildID                types.Int64  `tfsdk:"previous_build_id"`
	RootSuiteID                    types.String `tfsdk:"root_suite_id"`
	RootSuiteName                  types.String `tfsdk:"root_suite_name"`
	UpdatedBy                      types.String `tfsdk:"updated_by"`
	UpdatedDate                    types.String `tfsdk:"updated_date"`
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *TestPlanDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testPlanDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := strconv.Atoi(model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", fmt.Sprintf("plan_id must be a numeric string: %s", err.Error()))
		return
	}

	plan, err := d.client.TestPlanClient.GetTestPlanById(ctx, testplan.GetTestPlanByIdArgs{
		Project: &projectID,
		PlanId:  &planID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.Diagnostics.AddError("Test plan not found", fmt.Sprintf("No test plan found with id %d in project %s", planID, projectID))
			return
		}
		resp.Diagnostics.AddError("Error reading test plan", err.Error())
		return
	}
	if plan == nil {
		resp.Diagnostics.AddError("Test plan not found", fmt.Sprintf("No test plan found with id %d in project %s", planID, projectID))
		return
	}

	flattenTestPlanData(&model, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenTestPlanData maps API response → data source state model.
func flattenTestPlanData(model *testPlanDataModel, plan *testplan.TestPlan) {
	v := testPlanViewOf(plan)
	if plan.Id != nil {
		model.ID = v.ID
		model.PlanID = v.ID
	}
	model.Name = v.Name
	model.AreaPath = v.AreaPath
	model.IterationPath = v.IterationPath
	model.StartDate = testPlanDateString(types.StringNull(), plan.StartDate)
	model.EndDate = testPlanDateString(types.StringNull(), plan.EndDate)
	model.Description = types.StringValue(converter.ToString(plan.Description, ""))
	model.State = v.State
	model.Owner = v.Owner
	model.BuildID = v.BuildID
	model.BuildDefinitionID = v.BuildDefinitionID
	model.BuildDefinitionName = v.BuildDefinitionName
	model.ReleaseDefinitionID = v.ReleaseDefinitionID
	model.ReleaseEnvironmentDefinitionID = v.ReleaseEnvironmentDefinitionID
	model.SyncOutcomeAcrossSuites = v.SyncOutcomeAcrossSuites
	model.Revision = v.Revision
	model.PreviousBuildID = v.PreviousBuildID
	model.RootSuiteID = v.RootSuiteID
	model.RootSuiteName = v.RootSuiteName
	model.UpdatedBy = v.UpdatedBy
	model.UpdatedDate = testPlanDateString(types.StringNull(), plan.UpdatedDate)
}
