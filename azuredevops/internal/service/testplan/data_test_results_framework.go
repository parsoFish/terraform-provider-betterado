package testplan

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestResultsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestResultsDataSource)(nil)
)

// testResultsMaxPageSize is the largest page the service returns for results
// read without details (the API documents 1000).
const testResultsMaxPageSize = 1000

// testResultsOutcomes is every outcome the results endpoint accepts as a filter.
var testResultsOutcomes = []string{
	string(test.TestOutcomeValues.Unspecified),
	string(test.TestOutcomeValues.None),
	string(test.TestOutcomeValues.Passed),
	string(test.TestOutcomeValues.Failed),
	string(test.TestOutcomeValues.Inconclusive),
	string(test.TestOutcomeValues.Timeout),
	string(test.TestOutcomeValues.Aborted),
	string(test.TestOutcomeValues.Blocked),
	string(test.TestOutcomeValues.NotExecuted),
	string(test.TestOutcomeValues.Warning),
	string(test.TestOutcomeValues.Error),
	string(test.TestOutcomeValues.NotApplicable),
	string(test.TestOutcomeValues.Paused),
	string(test.TestOutcomeValues.InProgress),
	string(test.TestOutcomeValues.NotImpacted),
}

// TestResultsDataSource is the framework data source for betterado_test_results:
// the results of one test run, optionally filtered by outcome.
type TestResultsDataSource struct {
	client *client.AggregatedClient
}

// NewTestResultsDataSource returns the data source for betterado_test_results.
func NewTestResultsDataSource() datasource.DataSource {
	return &TestResultsDataSource{}
}

// testResultsModel is the state model for betterado_test_results.
type testResultsModel struct {
	ID        types.String     `tfsdk:"id"`
	ProjectID types.String     `tfsdk:"project_id"`
	RunID     types.String     `tfsdk:"run_id"`
	Outcomes  types.Set        `tfsdk:"outcomes"`
	Top       types.Int64      `tfsdk:"top"`
	Results   []testResultItem `tfsdk:"results"`
}

// testResultItem is one result in the results list.
type testResultItem struct {
	ID                types.String `tfsdk:"id"`
	TestCaseTitle     types.String `tfsdk:"test_case_title"`
	TestCaseID        types.String `tfsdk:"test_case_id"`
	AutomatedTestName types.String `tfsdk:"automated_test_name"`
	Outcome           types.String `tfsdk:"outcome"`
	State             types.String `tfsdk:"state"`
	DurationInMs      types.Int64  `tfsdk:"duration_in_ms"`
	FailureType       types.String `tfsdk:"failure_type"`
	ErrorMessage      types.String `tfsdk:"error_message"`
	Comment           types.String `tfsdk:"comment"`
	ComputerName      types.String `tfsdk:"computer_name"`
	Priority          types.Int64  `tfsdk:"priority"`
	StartedDate       types.String `tfsdk:"started_date"`
	CompletedDate     types.String `tfsdk:"completed_date"`
}

func (d *TestResultsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_results"
}

func (d *TestResultsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the test results of an Azure DevOps test run, optionally filtered by outcome.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, `<project_id>/<run_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that owns the test run.",
			},
			"run_id": schema.StringAttribute{
				Required:    true,
				Description: "The numeric ID of the test run to list results for.",
			},
			"outcomes": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only list results with one of these outcomes, for example `passed` or `failed`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(testResultsOutcomes...)),
				},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of results to return. When unset, every result is listed.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"results": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The matching test results.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                  schema.StringAttribute{Computed: true, Description: "The test result ID."},
						"test_case_title":     schema.StringAttribute{Computed: true, Description: "The title of the test."},
						"test_case_id":        schema.StringAttribute{Computed: true, Description: "The ID of the test case work item the result belongs to, empty when none."},
						"automated_test_name": schema.StringAttribute{Computed: true, Description: "The fully qualified name of the automated test."},
						"outcome":             schema.StringAttribute{Computed: true, Description: "The test outcome, for example `Passed` or `Failed`."},
						"state":               schema.StringAttribute{Computed: true, Description: "The test result state."},
						"duration_in_ms":      schema.Int64Attribute{Computed: true, Description: "The test duration in milliseconds."},
						"failure_type":        schema.StringAttribute{Computed: true, Description: "The failure type of the result."},
						"error_message":       schema.StringAttribute{Computed: true, Description: "The error message of the test execution."},
						"comment":             schema.StringAttribute{Computed: true, Description: "The comment stored with the result."},
						"computer_name":       schema.StringAttribute{Computed: true, Description: "The machine the test ran on."},
						"priority":            schema.Int64Attribute{Computed: true, Description: "The priority of the test."},
						"started_date":        schema.StringAttribute{Computed: true, Description: "When the test started, RFC3339 UTC."},
						"completed_date":      schema.StringAttribute{Computed: true, Description: "When the test completed, RFC3339 UTC."},
					},
				},
			},
		},
	}
}

func (d *TestResultsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := testListConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *TestResultsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config testResultsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	runID, err := testListNumericID("run_id", config.RunID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid run_id", err.Error())
		return
	}
	filter := test.GetTestResultsArgs{Project: &projectID, RunId: &runID}
	if !config.Outcomes.IsNull() {
		var names []string
		resp.Diagnostics.Append(config.Outcomes.ElementsAs(ctx, &names, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		outcomes := make([]test.TestOutcome, 0, len(names))
		for _, name := range names {
			outcomes = append(outcomes, test.TestOutcome(name))
		}
		filter.Outcomes = &outcomes
	}
	limit := 0
	if !config.Top.IsNull() {
		limit = int(config.Top.ValueInt64())
	}

	results, err := d.listResults(ctx, filter, limit)
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.Diagnostics.AddError("Test run not found", fmt.Sprintf("No test run found with id %d in project %s", runID, projectID))
			return
		}
		resp.Diagnostics.AddError("Error listing test results", fmt.Sprintf("Listing results of test run %d in project %s failed: %v", runID, projectID, err))
		return
	}

	config.ID = types.StringValue(fmt.Sprintf("%s/%d", projectID, runID))
	config.Results = flattenTestResultItems(results)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// listResults reads the results matching filter. With limit > 0 it returns at
// most limit results; with limit 0 it walks every page.
func (d *TestResultsDataSource) listResults(ctx context.Context, filter test.GetTestResultsArgs, limit int) ([]test.TestCaseResult, error) {
	results := make([]test.TestCaseResult, 0)
	for page := 0; page < testListMaxPages; page++ {
		pageSize := testResultsMaxPageSize
		if limit > 0 && limit-len(results) < pageSize {
			pageSize = limit - len(results)
		}
		args := filter
		args.Skip = converter.ToPtr(len(results))
		args.Top = converter.ToPtr(pageSize)

		got, err := d.client.TestClient.GetTestResults(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return results, nil
		}
		results = append(results, *got...)
		if len(*got) < pageSize || (limit > 0 && len(results) >= limit) {
			return results, nil
		}
	}
	return nil, fmt.Errorf("the service kept returning full pages after %d pages; narrow the listing with `outcomes` or `top`", testListMaxPages)
}

// flattenTestResultItems maps API results to list items.
func flattenTestResultItems(results []test.TestCaseResult) []testResultItem {
	items := make([]testResultItem, 0, len(results))
	for i := range results {
		r := &results[i]
		item := testResultItem{
			ID:                types.StringValue(""),
			TestCaseTitle:     types.StringValue(testListString(r.TestCaseTitle)),
			TestCaseID:        types.StringValue(""),
			AutomatedTestName: types.StringValue(testListString(r.AutomatedTestName)),
			Outcome:           types.StringValue(testListString(r.Outcome)),
			State:             types.StringValue(testListString(r.State)),
			DurationInMs:      types.Int64Value(0),
			FailureType:       types.StringValue(testListString(r.FailureType)),
			ErrorMessage:      types.StringValue(testListString(r.ErrorMessage)),
			Comment:           types.StringValue(testListString(r.Comment)),
			ComputerName:      types.StringValue(testListString(r.ComputerName)),
			Priority:          types.Int64Value(testListInt64(r.Priority)),
			StartedDate:       types.StringValue(testListTime(r.StartedDate)),
			CompletedDate:     types.StringValue(testListTime(r.CompletedDate)),
		}
		if r.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*r.Id))
		}
		if r.TestCase != nil {
			item.TestCaseID = types.StringValue(testListString(r.TestCase.Id))
		}
		if r.DurationInMs != nil {
			item.DurationInMs = types.Int64Value(int64(*r.DurationInMs))
		}
		items = append(items, item)
	}
	return items
}
