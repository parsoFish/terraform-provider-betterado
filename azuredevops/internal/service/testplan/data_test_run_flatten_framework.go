package testplan

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// testRunOutcomeFailed is the run statistic outcome that counts as a failed test.
const testRunOutcomeFailed = "Failed"

// testRunFlattener maps the API test run onto the data source model. Errors
// building a nested value are collected, not swallowed.
type testRunFlattener struct {
	diags diag.Diagnostics
}

// flattenTestRunData maps API response → data source state model.
func flattenTestRunData(model *testRunDataModel, run *test.TestRun) diag.Diagnostics {
	f := &testRunFlattener{}

	if run.Id != nil {
		model.ID = types.StringValue(fmt.Sprint(*run.Id))
		model.RunID = types.StringValue(fmt.Sprint(*run.Id))
	}
	model.Name = testRunStringOrEmpty(run.Name)
	model.State = testRunStringOrEmpty(run.State)
	model.TotalTests = testRunIntOrZero(run.TotalTests)
	model.PassedTests = testRunIntOrZero(run.PassedTests)
	model.FailedTests = types.Int64Value(testRunFailedCount(run.RunStatistics))
	model.StartedDate = testRunTimeOrEmpty(run.StartedDate)
	model.CompletedDate = testRunTimeOrEmpty(run.CompletedDate)

	model.Build = f.ref(run.Build)
	model.BuildConfiguration = f.buildConfiguration(run.BuildConfiguration)
	model.Comment = testRunString(run.Comment)
	model.Controller = testRunString(run.Controller)
	model.CreatedDate = testRunTime(run.CreatedDate)
	model.CustomFields = f.customFields(run.CustomFields)
	model.DropLocation = testRunString(run.DropLocation)
	model.DtlAutEnvironment = f.ref(run.DtlAutEnvironment)
	model.DtlEnvironment = f.ref(run.DtlEnvironment)
	model.DtlEnvironmentCreationDetails = f.environmentDetails(run.DtlEnvironmentCreationDetails)
	model.DueDate = testRunTime(run.DueDate)
	model.ErrorMessage = testRunString(run.ErrorMessage)
	model.Filter = f.filter(run.Filter)
	model.IncompleteTests = testRunInt(run.IncompleteTests)
	model.IsAutomated = testRunBool(run.IsAutomated)
	model.Iteration = testRunString(run.Iteration)
	model.LastUpdatedBy = f.identity(run.LastUpdatedBy)
	model.LastUpdatedDate = testRunTime(run.LastUpdatedDate)
	model.NotApplicableTests = testRunInt(run.NotApplicableTests)
	model.Owner = f.identity(run.Owner)
	model.Phase = testRunString(run.Phase)
	model.PipelineReference = f.pipelineReference(run.PipelineReference)
	model.Plan = f.ref(run.Plan)
	model.PostProcessState = testRunString(run.PostProcessState)
	model.Project = f.ref(run.Project)
	model.Release = f.release(run.Release)
	model.ReleaseEnvironmentURI = testRunString(run.ReleaseEnvironmentUri)
	model.ReleaseURI = testRunString(run.ReleaseUri)
	model.Revision = testRunInt(run.Revision)
	model.RunStatistics = f.statistics(run.RunStatistics)
	if run.Substate != nil {
		model.Substate = types.StringValue(string(*run.Substate))
	} else {
		model.Substate = types.StringNull()
	}
	model.Tags = f.tags(run.Tags)
	model.TestMessageLogID = testRunInt(run.TestMessageLogId)
	model.TestSettings = f.ref(run.TestSettings)
	model.UnanalyzedTests = testRunInt(run.UnanalyzedTests)
	model.WebAccessURL = testRunString(run.WebAccessUrl)

	return f.diags
}

// testRunFailedCount sums the run statistics whose outcome is Failed. The
// API's unanalyzedTests is a different metric (failures not yet analysed).
func testRunFailedCount(stats *[]test.RunStatistic) int64 {
	if stats == nil {
		return 0
	}
	var failed int64
	for _, s := range *stats {
		if s.Outcome != nil && *s.Outcome == testRunOutcomeFailed && s.Count != nil {
			failed += int64(*s.Count)
		}
	}
	return failed
}

// ── scalars ───────────────────────────────────────────────────────────────────

func testRunString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func testRunStringOrEmpty(s *string) types.String {
	if s == nil {
		return types.StringValue("")
	}
	return types.StringValue(*s)
}

func testRunInt(i *int) types.Int64 {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

func testRunIntOrZero(i *int) types.Int64 {
	if i == nil {
		return types.Int64Value(0)
	}
	return types.Int64Value(int64(*i))
}

func testRunBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func testRunTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func testRunTimeOrEmpty(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringValue("")
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// ── nested objects ────────────────────────────────────────────────────────────

// object builds a nested object value; a nil source means the API did not
// return it, which is a null object.
func (f *testRunFlattener) object(attrTypes map[string]attr.Type, present bool, values map[string]attr.Value) types.Object {
	if !present {
		return types.ObjectNull(attrTypes)
	}
	obj, d := types.ObjectValue(attrTypes, values)
	f.diags.Append(d...)
	return obj
}

func (f *testRunFlattener) ref(r *test.ShallowReference) types.Object {
	attrTypes := testRunDataObjectTypes(testRunDataRefAttribute(""))
	if r == nil {
		return f.object(attrTypes, false, nil)
	}
	return f.object(attrTypes, true, map[string]attr.Value{
		"id":   testRunString(r.Id),
		"name": testRunString(r.Name),
	})
}

func (f *testRunFlattener) identity(i *webapi.IdentityRef) types.Object {
	attrTypes := testRunDataObjectTypes(testRunDataIdentityAttribute(""))
	if i == nil {
		return f.object(attrTypes, false, nil)
	}
	return f.object(attrTypes, true, map[string]attr.Value{
		"id":           testRunString(i.Id),
		"display_name": testRunString(i.DisplayName),
		"unique_name":  testRunString(i.UniqueName),
		"descriptor":   testRunString(i.Descriptor),
	})
}

func (f *testRunFlattener) buildConfiguration(b *test.BuildConfiguration) types.Object {
	attrTypes := testRunDataObjectTypes(testRunDataBuildConfigurationAttribute())
	if b == nil {
		return f.object(attrTypes, false, nil)
	}
	return f.object(attrTypes, true, map[string]attr.Value{
		"id":                  testRunInt(b.Id),
		"branch_name":         testRunString(b.BranchName),
		"build_definition_id": testRunInt(b.BuildDefinitionId),
		"build_system":        testRunString(b.BuildSystem),
		"creation_date":       testRunTime(b.CreationDate),
		"flavor":              testRunString(b.Flavor),
		"number":              testRunString(b.Number),
		"platform":            testRunString(b.Platform),
		"project":             f.ref(b.Project),
		"repository_guid":     testRunString(b.RepositoryGuid),
		"repository_type":     testRunString(b.RepositoryType),
		"source_version":      testRunString(b.SourceVersion),
		"target_branch_name":  testRunString(b.TargetBranchName),
		"uri":                 testRunString(b.Uri),
	})
}

func (f *testRunFlattener) environmentDetails(e *test.DtlEnvironmentDetails) types.Object {
	attrTypes := testRunDataObjectTypes(testRunDataSchemaAttributes()["dtl_environment_creation_details"])
	if e == nil {
		return f.object(attrTypes, false, nil)
	}
	return f.object(attrTypes, true, map[string]attr.Value{
		"csm_content":       testRunString(e.CsmContent),
		"csm_parameters":    testRunString(e.CsmParameters),
		"subscription_name": testRunString(e.SubscriptionName),
	})
}

func (f *testRunFlattener) filter(r *test.RunFilter) types.Object {
	attrTypes := testRunDataObjectTypes(testRunDataSchemaAttributes()["filter"])
	if r == nil {
		return f.object(attrTypes, false, nil)
	}
	return f.object(attrTypes, true, map[string]attr.Value{
		"source_filter":    testRunString(r.SourceFilter),
		"test_case_filter": testRunString(r.TestCaseFilter),
	})
}

func (f *testRunFlattener) pipelineReference(p *test.PipelineReference) types.Object {
	attrTypes := testRunDataObjectTypes(testRunDataSchemaAttributes()["pipeline_reference"])
	if p == nil {
		return f.object(attrTypes, false, nil)
	}
	var stage, phase, job types.Object
	if p.StageReference != nil {
		stage = f.attempt(attrTypes["stage_reference"], "stage_name", p.StageReference.StageName, p.StageReference.Attempt)
	} else {
		stage = types.ObjectNull(attrTypes["stage_reference"].(types.ObjectType).AttrTypes)
	}
	if p.PhaseReference != nil {
		phase = f.attempt(attrTypes["phase_reference"], "phase_name", p.PhaseReference.PhaseName, p.PhaseReference.Attempt)
	} else {
		phase = types.ObjectNull(attrTypes["phase_reference"].(types.ObjectType).AttrTypes)
	}
	if p.JobReference != nil {
		job = f.attempt(attrTypes["job_reference"], "job_name", p.JobReference.JobName, p.JobReference.Attempt)
	} else {
		job = types.ObjectNull(attrTypes["job_reference"].(types.ObjectType).AttrTypes)
	}
	return f.object(attrTypes, true, map[string]attr.Value{
		"pipeline_id":     testRunInt(p.PipelineId),
		"stage_reference": stage,
		"phase_reference": phase,
		"job_reference":   job,
	})
}

// attempt builds a named, attempt-numbered pipeline reference object.
func (f *testRunFlattener) attempt(t attr.Type, nameKey string, name *string, attempt *int) types.Object {
	return f.object(t.(types.ObjectType).AttrTypes, true, map[string]attr.Value{
		nameKey:   testRunString(name),
		"attempt": testRunInt(attempt),
	})
}

func (f *testRunFlattener) release(r *test.ReleaseReference) types.Object {
	attrTypes := testRunDataObjectTypes(testRunDataReleaseAttribute())
	if r == nil {
		return f.object(attrTypes, false, nil)
	}
	return f.object(attrTypes, true, map[string]attr.Value{
		"id":                          testRunInt(r.Id),
		"name":                        testRunString(r.Name),
		"attempt":                     testRunInt(r.Attempt),
		"creation_date":               testRunTime(r.CreationDate),
		"definition_id":               testRunInt(r.DefinitionId),
		"environment_creation_date":   testRunTime(r.EnvironmentCreationDate),
		"environment_definition_id":   testRunInt(r.EnvironmentDefinitionId),
		"environment_definition_name": testRunString(r.EnvironmentDefinitionName),
		"environment_id":              testRunInt(r.EnvironmentId),
		"environment_name":            testRunString(r.EnvironmentName),
	})
}

// ── lists ─────────────────────────────────────────────────────────────────────

func (f *testRunFlattener) list(elem attr.Type, present bool, values []attr.Value) types.List {
	if !present {
		return types.ListNull(elem)
	}
	l, d := types.ListValue(elem, values)
	f.diags.Append(d...)
	return l
}

func (f *testRunFlattener) customFields(fields *[]test.CustomTestField) types.List {
	attrTypes := testRunDataObjectTypes(testRunDataSchemaAttributes()["custom_fields"])
	elem := types.ObjectType{AttrTypes: attrTypes}
	if fields == nil {
		return f.list(elem, false, nil)
	}
	values := make([]attr.Value, 0, len(*fields))
	for _, cf := range *fields {
		values = append(values, f.object(attrTypes, true, map[string]attr.Value{
			"field_name": testRunString(cf.FieldName),
			"value":      f.fieldValue(cf),
		}))
	}
	return f.list(elem, true, values)
}

// fieldValue renders a custom field value: strings as is, anything else as JSON.
func (f *testRunFlattener) fieldValue(cf test.CustomTestField) types.String {
	switch v := cf.Value.(type) {
	case nil:
		return types.StringNull()
	case string:
		return types.StringValue(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			f.diags.AddError("Error reading test run custom field", fmt.Sprintf("cannot render the value of custom field %q: %s", testRunStringOrEmpty(cf.FieldName).ValueString(), err))
			return types.StringNull()
		}
		return types.StringValue(string(b))
	}
}

func (f *testRunFlattener) statistics(stats *[]test.RunStatistic) types.List {
	attrTypes := testRunDataObjectTypes(testRunDataSchemaAttributes()["run_statistics"])
	elem := types.ObjectType{AttrTypes: attrTypes}
	if stats == nil {
		return f.list(elem, false, nil)
	}
	values := make([]attr.Value, 0, len(*stats))
	for _, s := range *stats {
		resolution := types.StringNull()
		if s.ResolutionState != nil {
			resolution = testRunString(s.ResolutionState.Name)
		}
		values = append(values, f.object(attrTypes, true, map[string]attr.Value{
			"count":                 testRunInt(s.Count),
			"outcome":               testRunString(s.Outcome),
			"state":                 testRunString(s.State),
			"resolution_state_name": resolution,
		}))
	}
	return f.list(elem, true, values)
}

func (f *testRunFlattener) tags(tags *[]test.TestTag) types.List {
	if tags == nil {
		return f.list(types.StringType, false, nil)
	}
	values := make([]attr.Value, 0, len(*tags))
	for _, t := range *tags {
		values = append(values, testRunString(t.Name))
	}
	return f.list(types.StringType, true, values)
}
