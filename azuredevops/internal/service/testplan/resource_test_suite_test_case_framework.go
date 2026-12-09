package testplan

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TestSuiteTestCaseResource)(nil)
	_ resource.ResourceWithConfigure   = (*TestSuiteTestCaseResource)(nil)
	_ resource.ResourceWithImportState = (*TestSuiteTestCaseResource)(nil)
)

// TestSuiteTestCaseResource is the terraform-plugin-framework implementation of
// betterado_test_suite_test_case: the membership of one test case (a work item of type
// Test Case) in one static test suite, with the configurations it is assigned.
type TestSuiteTestCaseResource struct {
	client *client.AggregatedClient
}

// NewTestSuiteTestCaseResource returns a new resource.Resource.
func NewTestSuiteTestCaseResource() resource.Resource {
	return &TestSuiteTestCaseResource{}
}

func (r *TestSuiteTestCaseResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_test_suite_test_case"
}

// testSuiteTestCaseModel is the state model of betterado_test_suite_test_case.
type testSuiteTestCaseModel struct {
	ID                              types.String `tfsdk:"id"`
	ProjectID                       types.String `tfsdk:"project_id"`
	PlanID                          types.String `tfsdk:"plan_id"`
	SuiteID                         types.String `tfsdk:"suite_id"`
	TestCaseID                      types.String `tfsdk:"test_case_id"`
	PointAssignmentConfigurationIDs types.Set    `tfsdk:"point_assignment_configuration_ids"`
}

var testSuiteTestCaseNumber = regexp.MustCompile(`^[0-9]+$`)

func testSuiteTestCaseNumericID(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:    true,
		Description: description,
		Validators: []validator.String{
			stringvalidator.RegexMatches(testSuiteTestCaseNumber, "must be a number"),
		},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

func (r *TestSuiteTestCaseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the membership of a test case in a test suite. The test case itself is a work item of type Test Case (`betterado_workitem`); destroying the membership removes the test case from the suite and leaves the work item.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project id>/<plan id>/<suite id>/<test case id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"plan_id":      testSuiteTestCaseNumericID("The id of the test plan holding the suite."),
			"suite_id":     testSuiteTestCaseNumericID("The id of the static test suite the test case belongs to."),
			"test_case_id": testSuiteTestCaseNumericID("The id of the test case work item."),
			"point_assignment_configuration_ids": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Ids of the test configurations the test case is assigned in the suite; one test point per configuration. When omitted the service assigns the plan's default configuration.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(testSuiteTestCaseNumber, "must be a number")),
				},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *TestSuiteTestCaseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// The service is eventually consistent after a write. Create and Update take the
// membership from the write's own response and, when that does not show what was
// written, poll the read until it does.
var (
	testSuiteTestCaseSettleTimeout  time.Duration // zero: the retry package's default
	testSuiteTestCaseSettleInterval time.Duration // zero: the retry package's default
)

// testSuiteTestCaseKey is a membership's ids, parsed.
type testSuiteTestCaseKey struct {
	project    string
	planID     int
	suiteID    int
	testCaseID int
}

func testSuiteTestCaseKeyOf(m *testSuiteTestCaseModel) (testSuiteTestCaseKey, error) {
	var key testSuiteTestCaseKey
	var err error
	key.project = m.ProjectID.ValueString()
	if key.planID, err = strconv.Atoi(m.PlanID.ValueString()); err != nil {
		return key, fmt.Errorf("invalid plan_id %q: %w", m.PlanID.ValueString(), err)
	}
	if key.suiteID, err = strconv.Atoi(m.SuiteID.ValueString()); err != nil {
		return key, fmt.Errorf("invalid suite_id %q: %w", m.SuiteID.ValueString(), err)
	}
	if key.testCaseID, err = strconv.Atoi(m.TestCaseID.ValueString()); err != nil {
		return key, fmt.Errorf("invalid test_case_id %q: %w", m.TestCaseID.ValueString(), err)
	}
	return key, nil
}

func (k testSuiteTestCaseKey) id() string {
	return fmt.Sprintf("%s/%d/%d/%d", k.project, k.planID, k.suiteID, k.testCaseID)
}

func (r *TestSuiteTestCaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testSuiteTestCaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := testSuiteTestCaseKeyOf(&plan)
	if err != nil {
		resp.Diagnostics.AddError("creating the suite test case", err.Error())
		return
	}
	sent, diags := testSuiteTestCaseExpand(ctx, &plan, key)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	written, err := r.client.TestPlanClient.AddTestCasesToSuite(ctx, testplan.AddTestCasesToSuiteArgs{
		SuiteTestCaseCreateUpdateParameters: &[]testplan.SuiteTestCaseCreateUpdateParameters{*sent},
		Project:                             &key.project,
		PlanId:                              &key.planID,
		SuiteId:                             &key.suiteID,
	})
	if err != nil {
		resp.Diagnostics.AddError("adding the test case to the suite", err.Error())
		return
	}

	plan.ID = types.StringValue(key.id())
	settled, err := r.settle(ctx, key, sent, written)
	if settled != nil {
		resp.Diagnostics.Append(testSuiteTestCaseFlatten(ctx, settled, &plan)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("adding the test case to the suite", err.Error())
		if settled == nil { // the test case is in the suite: track it, so that a destroy removes it
			testSuiteTestCaseFillUnknown(&plan)
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TestSuiteTestCaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state testSuiteTestCaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := testSuiteTestCaseKeyOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("reading the suite test case", err.Error())
		return
	}

	got, err := r.read(ctx, key)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading the suite test case", err.Error())
		return
	}
	if got == nil { // the suite no longer holds the test case
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(testSuiteTestCaseFlatten(ctx, got, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TestSuiteTestCaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state testSuiteTestCaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := testSuiteTestCaseKeyOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("updating the suite test case", err.Error())
		return
	}
	plan.ID = state.ID
	sent, diags := testSuiteTestCaseExpand(ctx, &plan, key)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	written, err := r.client.TestPlanClient.UpdateSuiteTestCases(ctx, testplan.UpdateSuiteTestCasesArgs{
		SuiteTestCaseCreateUpdateParameters: &[]testplan.SuiteTestCaseCreateUpdateParameters{*sent},
		Project:                             &key.project,
		PlanId:                              &key.planID,
		SuiteId:                             &key.suiteID,
	})
	if err != nil {
		resp.Diagnostics.AddError("updating the suite test case", err.Error())
		return
	}

	settled, err := r.settle(ctx, key, sent, written)
	if settled != nil {
		resp.Diagnostics.Append(testSuiteTestCaseFlatten(ctx, settled, &plan)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("updating the suite test case", err.Error())
		if settled != nil { // record what the service holds, so the next plan shows the difference
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		}
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TestSuiteTestCaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state testSuiteTestCaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := testSuiteTestCaseKeyOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("removing the test case from the suite", err.Error())
		return
	}
	ids := strconv.Itoa(key.testCaseID)
	if err := r.client.TestPlanClient.RemoveTestCasesFromSuite(ctx, testplan.RemoveTestCasesFromSuiteArgs{
		Project:     &key.project,
		PlanId:      &key.planID,
		SuiteId:     &key.suiteID,
		TestCaseIds: &ids,
	}); err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("removing the test case from the suite", err.Error())
	}
}

// ImportState takes "<project id>/<plan id>/<suite id>/<test case id>".
func (r *TestSuiteTestCaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 4 || parts[0] == "" || !testSuiteTestCaseNumber.MatchString(parts[1]) ||
		!testSuiteTestCaseNumber.MatchString(parts[2]) || !testSuiteTestCaseNumber.MatchString(parts[3]) {
		resp.Diagnostics.AddError("importing the suite test case",
			fmt.Sprintf("the import id %q is not <project id>/<plan id>/<suite id>/<test case id>", req.ID))
		return
	}
	model := testSuiteTestCaseModel{
		ID: types.StringValue(req.ID), ProjectID: types.StringValue(parts[0]), PlanID: types.StringValue(parts[1]),
		SuiteID: types.StringValue(parts[2]), TestCaseID: types.StringValue(parts[3]),
	}
	key, err := testSuiteTestCaseKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("importing the suite test case", err.Error())
		return
	}
	got, err := r.read(ctx, key)
	if err != nil {
		resp.Diagnostics.AddError("importing the suite test case", err.Error())
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("importing the suite test case", fmt.Sprintf("test case %d is not in suite %d of plan %d", key.testCaseID, key.suiteID, key.planID))
		return
	}
	resp.Diagnostics.Append(testSuiteTestCaseFlatten(ctx, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// read returns the suite's entry for the test case, nil when the suite holds none.
func (r *TestSuiteTestCaseResource) read(ctx context.Context, key testSuiteTestCaseKey) (*testplan.TestCase, error) {
	id := strconv.Itoa(key.testCaseID)
	got, err := r.client.TestPlanClient.GetTestCase(ctx, testplan.GetTestCaseArgs{
		Project:    &key.project,
		PlanId:     &key.planID,
		SuiteId:    &key.suiteID,
		TestCaseId: &id,
	})
	if err != nil {
		return nil, err
	}
	return testSuiteTestCaseFind(got, key.testCaseID), nil
}

// settle returns the membership once it shows what was sent. It starts from the write's
// own response and falls back to polling the read; on a timeout it returns the last
// reading (nil when the suite never showed the test case) with an error.
func (r *TestSuiteTestCaseResource) settle(ctx context.Context, key testSuiteTestCaseKey, sent *testplan.SuiteTestCaseCreateUpdateParameters, written *[]testplan.TestCase) (*testplan.TestCase, error) {
	if entry := testSuiteTestCaseFind(written, key.testCaseID); entry != nil && testSuiteTestCaseMatches(sent, entry) {
		return entry, nil
	}
	var last *testplan.TestCase
	got, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("the suite to report test case %d with the written configurations", key.testCaseID),
		Timeout:   testSuiteTestCaseSettleTimeout,
		Interval:  testSuiteTestCaseSettleInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*testplan.TestCase, bool, error) {
		got, err := r.read(ctx, key)
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil, false, err
			}
			return nil, false, fmt.Errorf("reading the suite test case after writing it: %w", err)
		}
		if got == nil {
			return nil, false, nil
		}
		last = got
		return got, testSuiteTestCaseMatches(sent, got), nil
	})
	if err != nil {
		var timeout *retry.TimeoutError
		if errors.As(err, &timeout) && !errors.Is(err, context.DeadlineExceeded) {
			if last == nil {
				return nil, fmt.Errorf("the suite did not report test case %d within %s", key.testCaseID, timeout.Timeout)
			}
			return last, fmt.Errorf("the service did not apply the configurations of test case %d within %s", key.testCaseID, timeout.Timeout)
		}
		return last, err
	}
	return got, nil
}

// testSuiteTestCaseFind picks the entry of the test case out of a response.
func testSuiteTestCaseFind(list *[]testplan.TestCase, testCaseID int) *testplan.TestCase {
	if list == nil {
		return nil
	}
	for i := range *list {
		entry := &(*list)[i]
		if entry.WorkItem != nil && entry.WorkItem.Id != nil && *entry.WorkItem.Id == testCaseID {
			return entry
		}
	}
	return nil
}

// testSuiteTestCaseConfigurations is the distinct configuration ids of an entry's points.
func testSuiteTestCaseConfigurations(entry *testplan.TestCase) []string {
	seen := map[string]bool{}
	if entry.PointAssignments != nil {
		for _, point := range *entry.PointAssignments {
			if point.ConfigurationId != nil {
				seen[strconv.Itoa(*point.ConfigurationId)] = true
			}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// testSuiteTestCaseMatches says whether an entry shows what was sent: the test case is
// in the suite and, when configurations were sent, holds exactly those.
func testSuiteTestCaseMatches(sent *testplan.SuiteTestCaseCreateUpdateParameters, entry *testplan.TestCase) bool {
	if sent.PointAssignments == nil {
		return true
	}
	want := make([]string, 0, len(*sent.PointAssignments))
	for _, point := range *sent.PointAssignments {
		if point.ConfigurationId != nil {
			want = append(want, strconv.Itoa(*point.ConfigurationId))
		}
	}
	sort.Strings(want)
	have := testSuiteTestCaseConfigurations(entry)
	if len(want) != len(have) {
		return false
	}
	for i := range want {
		if want[i] != have[i] {
			return false
		}
	}
	return true
}

// testSuiteTestCaseExpand builds the write body of a plan: the test case, and the
// configurations when the plan fixes them.
func testSuiteTestCaseExpand(ctx context.Context, m *testSuiteTestCaseModel, key testSuiteTestCaseKey) (*testplan.SuiteTestCaseCreateUpdateParameters, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := &testplan.SuiteTestCaseCreateUpdateParameters{WorkItem: &testplan.WorkItem{Id: converter.Int(key.testCaseID)}}
	if m.PointAssignmentConfigurationIDs.IsNull() || m.PointAssignmentConfigurationIDs.IsUnknown() {
		return out, diags
	}
	var ids []string
	diags.Append(m.PointAssignmentConfigurationIDs.ElementsAs(ctx, &ids, false)...)
	points := make([]testplan.Configuration, 0, len(ids))
	for _, id := range ids {
		configurationID, err := strconv.Atoi(id)
		if err != nil {
			diags.AddError("Invalid configuration id", fmt.Sprintf("%q: %v", id, err))
			continue
		}
		points = append(points, testplan.Configuration{ConfigurationId: converter.Int(configurationID)})
	}
	sort.Slice(points, func(i, j int) bool { return *points[i].ConfigurationId < *points[j].ConfigurationId })
	out.PointAssignments = &points
	return out, diags
}

// testSuiteTestCaseFlatten maps the service's entry onto the model.
func testSuiteTestCaseFlatten(ctx context.Context, entry *testplan.TestCase, m *testSuiteTestCaseModel) diag.Diagnostics {
	set, diags := types.SetValueFrom(ctx, types.StringType, testSuiteTestCaseConfigurations(entry))
	m.PointAssignmentConfigurationIDs = set
	return diags
}

// testSuiteTestCaseFillUnknown turns a value a failed read left unknown into a known one.
func testSuiteTestCaseFillUnknown(m *testSuiteTestCaseModel) {
	if m.PointAssignmentConfigurationIDs.IsUnknown() {
		m.PointAssignmentConfigurationIDs = types.SetNull(types.StringType)
	}
}
