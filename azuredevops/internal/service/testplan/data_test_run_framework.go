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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestRunDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestRunDataSource)(nil)
)

// TestRunDataSource is the terraform-plugin-framework implementation of the
// betterado_test_run data source.
type TestRunDataSource struct {
	client *client.AggregatedClient
}

// NewTestRunDataSource returns a new datasource.DataSource for betterado_test_run.
func NewTestRunDataSource() datasource.DataSource {
	return &TestRunDataSource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *TestRunDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_run"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *TestRunDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a test run by id. Test runs are created by pipelines and test tooling, not by Terraform.",
		Attributes:  testRunDataSchemaAttributes(),
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *TestRunDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testRunDataModel is the Terraform state model for the betterado_test_run data source.
type testRunDataModel struct {
	ID                            types.String `tfsdk:"id"`
	ProjectID                     types.String `tfsdk:"project_id"`
	RunID                         types.String `tfsdk:"run_id"`
	Name                          types.String `tfsdk:"name"`
	State                         types.String `tfsdk:"state"`
	TotalTests                    types.Int64  `tfsdk:"total_tests"`
	PassedTests                   types.Int64  `tfsdk:"passed_tests"`
	FailedTests                   types.Int64  `tfsdk:"failed_tests"`
	StartedDate                   types.String `tfsdk:"started_date"`
	CompletedDate                 types.String `tfsdk:"completed_date"`
	Build                         types.Object `tfsdk:"build"`
	BuildConfiguration            types.Object `tfsdk:"build_configuration"`
	Comment                       types.String `tfsdk:"comment"`
	Controller                    types.String `tfsdk:"controller"`
	CreatedDate                   types.String `tfsdk:"created_date"`
	CustomFields                  types.List   `tfsdk:"custom_fields"`
	DropLocation                  types.String `tfsdk:"drop_location"`
	DtlAutEnvironment             types.Object `tfsdk:"dtl_aut_environment"`
	DtlEnvironment                types.Object `tfsdk:"dtl_environment"`
	DtlEnvironmentCreationDetails types.Object `tfsdk:"dtl_environment_creation_details"`
	DueDate                       types.String `tfsdk:"due_date"`
	ErrorMessage                  types.String `tfsdk:"error_message"`
	Filter                        types.Object `tfsdk:"filter"`
	IncompleteTests               types.Int64  `tfsdk:"incomplete_tests"`
	IsAutomated                   types.Bool   `tfsdk:"is_automated"`
	Iteration                     types.String `tfsdk:"iteration"`
	LastUpdatedBy                 types.Object `tfsdk:"last_updated_by"`
	LastUpdatedDate               types.String `tfsdk:"last_updated_date"`
	NotApplicableTests            types.Int64  `tfsdk:"not_applicable_tests"`
	Owner                         types.Object `tfsdk:"owner"`
	Phase                         types.String `tfsdk:"phase"`
	PipelineReference             types.Object `tfsdk:"pipeline_reference"`
	Plan                          types.Object `tfsdk:"plan"`
	PostProcessState              types.String `tfsdk:"post_process_state"`
	Project                       types.Object `tfsdk:"project"`
	Release                       types.Object `tfsdk:"release"`
	ReleaseEnvironmentURI         types.String `tfsdk:"release_environment_uri"`
	ReleaseURI                    types.String `tfsdk:"release_uri"`
	Revision                      types.Int64  `tfsdk:"revision"`
	RunStatistics                 types.List   `tfsdk:"run_statistics"`
	Substate                      types.String `tfsdk:"substate"`
	Tags                          types.List   `tfsdk:"tags"`
	TestMessageLogID              types.Int64  `tfsdk:"test_message_log_id"`
	TestSettings                  types.Object `tfsdk:"test_settings"`
	UnanalyzedTests               types.Int64  `tfsdk:"unanalyzed_tests"`
	WebAccessURL                  types.String `tfsdk:"web_access_url"`
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *TestRunDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testRunDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	runID, err := strconv.Atoi(model.RunID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid run_id", fmt.Sprintf("run_id must be a numeric string: %s", err.Error()))
		return
	}

	run, err := d.client.TestClient.GetTestRunById(ctx, test.GetTestRunByIdArgs{
		Project: &projectID,
		RunId:   &runID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.Diagnostics.AddError(
				"Test run not found",
				fmt.Sprintf("No test run found with id %d in project %s", runID, projectID),
			)
			return
		}
		resp.Diagnostics.AddError("Error reading test run", err.Error())
		return
	}
	if run == nil {
		resp.Diagnostics.AddError("Test run not found", fmt.Sprintf("No test run found with id %d in project %s", runID, projectID))
		return
	}

	resp.Diagnostics.Append(flattenTestRunData(&model, run)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
