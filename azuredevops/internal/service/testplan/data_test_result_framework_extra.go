package testplan

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
)

// The attributes below complete the betterado_test_result data source: every
// remaining field of GET {project}/_apis/test/Runs/{runId}/Results/{id}. They
// reuse the nested shapes of data_test_result_framework_detail.go and are
// read-only; a field the service omits is null.

func testResultSubResultAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                schema.Int64Attribute{Computed: true, Description: "Id of the sub result."},
		"parent_id":         schema.Int64Attribute{Computed: true, Description: "Id of the immediate parent sub result; null for a sub result directly under the test result."},
		"sequence_id":       schema.Int64Attribute{Computed: true, Description: "Index number of the sub result."},
		"display_name":      schema.StringAttribute{Computed: true, Description: "Name of the sub result."},
		"outcome":           schema.StringAttribute{Computed: true, Description: "Outcome of the sub result."},
		"comment":           schema.StringAttribute{Computed: true, Description: "Comment on the sub result."},
		"computer_name":     schema.StringAttribute{Computed: true, Description: "Machine on which the sub result executed."},
		"error_message":     schema.StringAttribute{Computed: true, Description: "Error message of the sub result."},
		"stack_trace":       schema.StringAttribute{Computed: true, Description: "Stack trace of the sub result."},
		"duration_in_ms":    schema.Int64Attribute{Computed: true, Description: "Duration of the sub result in milliseconds."},
		"started_date":      schema.StringAttribute{Computed: true, Description: "Sub result start time (RFC3339, UTC)."},
		"completed_date":    schema.StringAttribute{Computed: true, Description: "Sub result completion time (RFC3339, UTC)."},
		"last_updated_date": schema.StringAttribute{Computed: true, Description: "Time the sub result was last updated (RFC3339, UTC)."},
		"result_group_type": schema.StringAttribute{Computed: true, Description: "Hierarchy type of the sub result (none, rerun, dataDriven, orderedTest, generic)."},
		"configuration":     testResultRefObject("Test configuration of the sub result."),
		"test_result": schema.SingleNestedAttribute{Computed: true, Description: "Reference to the test result the sub result belongs to.", Attributes: map[string]schema.Attribute{
			"result_id": schema.Int64Attribute{Computed: true, Description: "Test result id."},
			"run_id":    schema.Int64Attribute{Computed: true, Description: "Test run id."},
		}},
		"custom_fields": schema.ListNestedAttribute{Computed: true, Description: "Additional properties of the sub result.", NestedObject: schema.NestedAttributeObject{Attributes: testResultCustomFieldAttributes()}},
	}
}

func testResultCustomFieldAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"field_name": schema.StringAttribute{Computed: true, Description: "Field name."},
		"value":      schema.StringAttribute{Computed: true, Description: "Field value; a non-string value is JSON-encoded."},
	}
}

func testResultIdentifierObject() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{Computed: true, Attributes: map[string]schema.Attribute{
		"result_id": schema.Int64Attribute{Computed: true},
		"run_id":    schema.Int64Attribute{Computed: true},
	}}
}

// testResultExtraAttributes returns the computed attributes that complete the
// data source.
func testResultExtraAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"priority":               schema.Int64Attribute{Computed: true, Description: "Priority of the test."},
		"project":                testResultRefObject("Project the test result belongs to."),
		"release":                testResultRefObject("Release associated with the test result."),
		"release_reference":      schema.SingleNestedAttribute{Computed: true, Description: "Detailed reference to the release associated with the test result.", Attributes: testResultFailingSinceReleaseAttributes()},
		"reset_count":            schema.Int64Attribute{Computed: true, Description: "Number of times the result was reset."},
		"resolution_state":       schema.StringAttribute{Computed: true, Description: "Resolution state of the test result."},
		"resolution_state_id":    schema.Int64Attribute{Computed: true, Description: "Id of the resolution state."},
		"result_group_type":      schema.StringAttribute{Computed: true, Description: "Hierarchy type of the result (none, rerun, dataDriven, orderedTest, generic)."},
		"revision":               schema.Int64Attribute{Computed: true, Description: "Revision number of the test result."},
		"run_by":                 testResultIdentityObject("Identity that ran the test."),
		"stack_trace":            schema.StringAttribute{Computed: true, Description: "Stack trace of the failure."},
		"started_date":           schema.StringAttribute{Computed: true, Description: "Time the test execution started (RFC3339, UTC)."},
		"state":                  schema.StringAttribute{Computed: true, Description: "State of the test result."},
		"sub_results":            schema.ListNestedAttribute{Computed: true, Description: "Sub results of the test result, the whole tree flattened depth first: a sub result names its parent in parent_id.", NestedObject: schema.NestedAttributeObject{Attributes: testResultSubResultAttributes()}},
		"test_case":              testResultRefObject("Test case the result belongs to."),
		"test_case_reference_id": schema.Int64Attribute{Computed: true, Description: "Reference id of the test case."},
		"test_case_revision":     schema.Int64Attribute{Computed: true, Description: "Revision of the test case."},
		"test_plan":              testResultRefObject("Test plan the result belongs to."),
		"test_point":             testResultRefObject("Test point the result belongs to."),
		"test_run":               testResultRefObject("Test run the result belongs to."),
		"test_suite":             testResultRefObject("Test suite the result belongs to."),
	}
}

type testResultIdentifierModel struct {
	ResultID types.Int64 `tfsdk:"result_id"`
	RunID    types.Int64 `tfsdk:"run_id"`
}

type testResultSubResultModel struct {
	ID              types.Int64  `tfsdk:"id"`
	ParentID        types.Int64  `tfsdk:"parent_id"`
	SequenceID      types.Int64  `tfsdk:"sequence_id"`
	DisplayName     types.String `tfsdk:"display_name"`
	Outcome         types.String `tfsdk:"outcome"`
	Comment         types.String `tfsdk:"comment"`
	ComputerName    types.String `tfsdk:"computer_name"`
	ErrorMessage    types.String `tfsdk:"error_message"`
	StackTrace      types.String `tfsdk:"stack_trace"`
	DurationInMs    types.Int64  `tfsdk:"duration_in_ms"`
	StartedDate     types.String `tfsdk:"started_date"`
	CompletedDate   types.String `tfsdk:"completed_date"`
	LastUpdatedDate types.String `tfsdk:"last_updated_date"`
	ResultGroupType types.String `tfsdk:"result_group_type"`
	Configuration   types.Object `tfsdk:"configuration"`
	TestResult      types.Object `tfsdk:"test_result"`
	CustomFields    types.List   `tfsdk:"custom_fields"`
}

// testResultObjectOrNull builds the object from build() when present, else a null
// object of the given type.
func testResultObjectOrNull(ctx context.Context, diags *diag.Diagnostics, typ attr.Type, present bool, build func() any) types.Object {
	if !present {
		return types.ObjectNull(typ.(types.ObjectType).AttrTypes)
	}
	return testResultObjectFrom(ctx, diags, typ, build())
}

func testResultGroupType(g *test.ResultGroupType) types.String {
	if g == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*g))
}

func testResultFlattenReleaseReference(ctx context.Context, diags *diag.Diagnostics, r *test.ReleaseReference) types.Object {
	typ := testResultObjectType(schema.SingleNestedAttribute{Computed: true, Attributes: testResultFailingSinceReleaseAttributes()})
	return testResultObjectOrNull(ctx, diags, typ, r != nil, func() any {
		return testResultFailingSinceReleaseModel{
			ID:                        testResultInt(r.Id),
			Name:                      types.StringPointerValue(r.Name),
			Attempt:                   testResultInt(r.Attempt),
			CreationDate:              testResultTime(r.CreationDate),
			DefinitionID:              testResultInt(r.DefinitionId),
			EnvironmentCreationDate:   testResultTime(r.EnvironmentCreationDate),
			EnvironmentDefinitionID:   testResultInt(r.EnvironmentDefinitionId),
			EnvironmentDefinitionName: types.StringPointerValue(r.EnvironmentDefinitionName),
			EnvironmentID:             testResultInt(r.EnvironmentId),
			EnvironmentName:           types.StringPointerValue(r.EnvironmentName),
		}
	})
}

func testResultFlattenIdentifier(ctx context.Context, diags *diag.Diagnostics, id *test.TestCaseResultIdentifier) types.Object {
	typ := testResultObjectType(testResultIdentifierObject())
	return testResultObjectOrNull(ctx, diags, typ, id != nil, func() any {
		return testResultIdentifierModel{ResultID: testResultInt(id.TestResultId), RunID: testResultInt(id.TestRunId)}
	})
}

// testResultFlattenSubResults flattens a tree of sub results into one list, depth
// first, every entry keeping its parent_id: a schema cannot nest to an unbounded
// depth, and the list loses no information.
func testResultFlattenSubResults(ctx context.Context, diags *diag.Diagnostics, in *[]test.TestSubResult) types.List {
	elem := testResultListElemType(schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: testResultSubResultAttributes()}})
	if in == nil {
		return types.ListNull(elem)
	}
	out := []testResultSubResultModel{}
	var walk func(subs []test.TestSubResult)
	walk = func(subs []test.TestSubResult) {
		for i := range subs {
			s := &subs[i]
			out = append(out, testResultSubResultModel{
				ID:              testResultInt(s.Id),
				ParentID:        testResultInt(s.ParentId),
				SequenceID:      testResultInt(s.SequenceId),
				DisplayName:     types.StringPointerValue(s.DisplayName),
				Outcome:         types.StringPointerValue(s.Outcome),
				Comment:         types.StringPointerValue(s.Comment),
				ComputerName:    types.StringPointerValue(s.ComputerName),
				ErrorMessage:    types.StringPointerValue(s.ErrorMessage),
				StackTrace:      types.StringPointerValue(s.StackTrace),
				DurationInMs:    testResultUint64(s.DurationInMs),
				StartedDate:     testResultTime(s.StartedDate),
				CompletedDate:   testResultTime(s.CompletedDate),
				LastUpdatedDate: testResultTime(s.LastUpdatedDate),
				ResultGroupType: testResultGroupType(s.ResultGroupType),
				Configuration:   testResultFlattenRef(ctx, diags, s.Configuration),
				TestResult:      testResultFlattenIdentifier(ctx, diags, s.TestResult),
				CustomFields:    testResultFlattenCustomFields(ctx, diags, s.CustomFields),
			})
			if s.SubResults != nil {
				walk(*s.SubResults)
			}
		}
	}
	walk(*in)
	return testResultListFrom(ctx, diags, elem, out)
}

// testResultFlattenExtra maps the remaining TestCaseResult fields onto the data
// source model.
func testResultFlattenExtra(ctx context.Context, model *testResultDataModel, result *test.TestCaseResult) diag.Diagnostics {
	var diags diag.Diagnostics
	model.Priority = testResultInt(result.Priority)
	model.Project = testResultFlattenRef(ctx, &diags, result.Project)
	model.Release = testResultFlattenRef(ctx, &diags, result.Release)
	model.ReleaseReference = testResultFlattenReleaseReference(ctx, &diags, result.ReleaseReference)
	model.ResetCount = testResultInt(result.ResetCount)
	model.ResolutionState = types.StringPointerValue(result.ResolutionState)
	model.ResolutionStateID = testResultInt(result.ResolutionStateId)
	model.ResultGroupType = testResultGroupType(result.ResultGroupType)
	model.Revision = testResultInt(result.Revision)
	model.RunBy = testResultFlattenIdentity(ctx, &diags, result.RunBy)
	model.StackTrace = types.StringPointerValue(result.StackTrace)
	model.StartedDate = testResultTime(result.StartedDate)
	model.State = types.StringPointerValue(result.State)
	model.SubResults = testResultFlattenSubResults(ctx, &diags, result.SubResults)
	model.TestCase = testResultFlattenRef(ctx, &diags, result.TestCase)
	model.TestCaseReferenceID = testResultInt(result.TestCaseReferenceId)
	model.TestCaseRevision = testResultInt(result.TestCaseRevision)
	model.TestPlan = testResultFlattenRef(ctx, &diags, result.TestPlan)
	model.TestPoint = testResultFlattenRef(ctx, &diags, result.TestPoint)
	model.TestRun = testResultFlattenRef(ctx, &diags, result.TestRun)
	model.TestSuite = testResultFlattenRef(ctx, &diags, result.TestSuite)
	return diags
}
