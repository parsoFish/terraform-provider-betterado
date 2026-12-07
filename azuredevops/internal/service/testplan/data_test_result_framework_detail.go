package testplan

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// testResultDetailsToInclude asks the service for the iteration details, the
// linked work items (associated bugs) and the sub results of a result: without
// it the API returns only the core fields.
const testResultDetailsToInclude = test.ResultDetails("iterations,workItems,subResults")

// ── Nested attribute shapes of the betterado_test_result data source ─────────
//
// Every attribute below is computed: the API returns it on
// GET {project}/_apis/test/Runs/{runId}/Results/{id} and nothing is written back.
// Absent values are null (not "" or 0), so a result that does not carry a field
// is distinguishable from one that carries an empty value.

func testResultRefAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":   schema.StringAttribute{Computed: true, Description: "Identifier of the referenced resource."},
		"name": schema.StringAttribute{Computed: true, Description: "Name of the referenced resource."},
	}
}

func testResultIdentityAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, Description: "Identity id."},
		"display_name": schema.StringAttribute{Computed: true, Description: "Display name of the identity."},
		"unique_name":  schema.StringAttribute{Computed: true, Description: "Unique name (sign-in name) of the identity."},
		"descriptor":   schema.StringAttribute{Computed: true, Description: "Graph descriptor of the identity."},
	}
}

func testResultBuildReferenceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":            schema.Int64Attribute{Computed: true, Description: "Build id."},
		"branch_name":   schema.StringAttribute{Computed: true, Description: "Branch name."},
		"build_system":  schema.StringAttribute{Computed: true, Description: "Build system."},
		"definition_id": schema.Int64Attribute{Computed: true, Description: "Build definition id."},
		"number":        schema.StringAttribute{Computed: true, Description: "Build number."},
		"repository_id": schema.StringAttribute{Computed: true, Description: "Repository id."},
		"uri":           schema.StringAttribute{Computed: true, Description: "Build URI."},
	}
}

func testResultFailingSinceReleaseAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                          schema.Int64Attribute{Computed: true, Description: "Release id."},
		"name":                        schema.StringAttribute{Computed: true, Description: "Release name."},
		"attempt":                     schema.Int64Attribute{Computed: true, Description: "Release attempt number."},
		"creation_date":               schema.StringAttribute{Computed: true, Description: "Release creation date (RFC3339, UTC)."},
		"definition_id":               schema.Int64Attribute{Computed: true, Description: "Release definition id."},
		"environment_creation_date":   schema.StringAttribute{Computed: true, Description: "Environment creation date (RFC3339, UTC)."},
		"environment_definition_id":   schema.Int64Attribute{Computed: true, Description: "Release environment definition id."},
		"environment_definition_name": schema.StringAttribute{Computed: true, Description: "Release environment definition name."},
		"environment_id":              schema.Int64Attribute{Computed: true, Description: "Release environment id."},
		"environment_name":            schema.StringAttribute{Computed: true, Description: "Release environment name."},
	}
}

func testResultRefObject(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{Computed: true, Description: desc, Attributes: testResultRefAttributes()}
}

func testResultIdentityObject(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{Computed: true, Description: desc, Attributes: testResultIdentityAttributes()}
}

func testResultBuildReferenceObject(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{Computed: true, Description: desc, Attributes: testResultBuildReferenceAttributes()}
}

func testResultFailingSinceObject() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: "When the test started failing.",
		Attributes: map[string]schema.Attribute{
			"build":   testResultBuildReferenceObject("Build since which the test fails."),
			"date":    schema.StringAttribute{Computed: true, Description: "Time since failing (RFC3339, UTC)."},
			"release": schema.SingleNestedAttribute{Computed: true, Description: "Release since which the test fails.", Attributes: testResultFailingSinceReleaseAttributes()},
		},
	}
}

func testResultIterationAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":             schema.Int64Attribute{Computed: true, Description: "Iteration result id."},
		"comment":        schema.StringAttribute{Computed: true, Description: "Comment on the iteration result."},
		"outcome":        schema.StringAttribute{Computed: true, Description: "Outcome of the iteration."},
		"error_message":  schema.StringAttribute{Computed: true, Description: "Error message of the iteration."},
		"duration_in_ms": schema.Float64Attribute{Computed: true, Description: "Duration of the iteration in milliseconds."},
		"started_date":   schema.StringAttribute{Computed: true, Description: "Iteration start time (RFC3339, UTC)."},
		"completed_date": schema.StringAttribute{Computed: true, Description: "Iteration completion time (RFC3339, UTC)."},
		"action_results": schema.ListNestedAttribute{Computed: true, Description: "Step results of the iteration.", NestedObject: schema.NestedAttributeObject{Attributes: testResultActionResultAttributes()}},
		"parameters":     schema.ListNestedAttribute{Computed: true, Description: "Parameters of the iteration.", NestedObject: schema.NestedAttributeObject{Attributes: testResultParameterAttributes()}},
		"attachments":    schema.ListNestedAttribute{Computed: true, Description: "Attachments of the iteration.", NestedObject: schema.NestedAttributeObject{Attributes: testResultIterationAttachmentAttributes()}},
	}
}

func testResultActionResultAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"action_path":          schema.StringAttribute{Computed: true, Description: "Path identifier of the test step."},
		"iteration_id":         schema.Int64Attribute{Computed: true, Description: "Iteration id of the step result."},
		"step_identifier":      schema.StringAttribute{Computed: true, Description: "Step id within the test case."},
		"outcome":              schema.StringAttribute{Computed: true, Description: "Outcome of the step."},
		"error_message":        schema.StringAttribute{Computed: true, Description: "Error message of the step."},
		"comment":              schema.StringAttribute{Computed: true, Description: "Comment on the step."},
		"duration_in_ms":       schema.Float64Attribute{Computed: true, Description: "Duration of the step in milliseconds."},
		"started_date":         schema.StringAttribute{Computed: true, Description: "Step start time (RFC3339, UTC)."},
		"completed_date":       schema.StringAttribute{Computed: true, Description: "Step completion time (RFC3339, UTC)."},
		"shared_step_id":       schema.Int64Attribute{Computed: true, Description: "Work item id of the shared step, if the step is shared."},
		"shared_step_revision": schema.Int64Attribute{Computed: true, Description: "Revision of the shared step work item."},
	}
}

func testResultParameterAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"parameter_name":  schema.StringAttribute{Computed: true, Description: "Parameter name."},
		"value":           schema.StringAttribute{Computed: true, Description: "Parameter value."},
		"action_path":     schema.StringAttribute{Computed: true, Description: "Test step path where the parameter is referenced."},
		"iteration_id":    schema.Int64Attribute{Computed: true, Description: "Iteration id."},
		"step_identifier": schema.StringAttribute{Computed: true, Description: "Step id within the test case."},
	}
}

func testResultIterationAttachmentAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.Int64Attribute{Computed: true, Description: "Attachment id."},
		"name":         schema.StringAttribute{Computed: true, Description: "Attachment name."},
		"size":         schema.Int64Attribute{Computed: true, Description: "Attachment size in bytes."},
		"action_path":  schema.StringAttribute{Computed: true, Description: "Path identifier of the test step."},
		"iteration_id": schema.Int64Attribute{Computed: true, Description: "Iteration id."},
	}
}

// testResultDetailAttributes returns the computed attributes added to the data
// source beyond its original six result fields.
func testResultDetailAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"afn_strip_id":           schema.Int64Attribute{Computed: true, Description: "Test attachment id of the action recording."},
		"area":                   testResultRefObject("Area path of the test."),
		"associated_bugs":        schema.ListNestedAttribute{Computed: true, Description: "Bugs linked to the test result.", NestedObject: schema.NestedAttributeObject{Attributes: testResultRefAttributes()}},
		"automated_test_id":      schema.StringAttribute{Computed: true, Description: "Id representing the test method in a dll."},
		"automated_test_name":    schema.StringAttribute{Computed: true, Description: "Fully qualified name of the executed test."},
		"automated_test_storage": schema.StringAttribute{Computed: true, Description: "Container to which the test belongs."},
		"automated_test_type":    schema.StringAttribute{Computed: true, Description: "Type of automated test."},
		"automated_test_type_id": schema.StringAttribute{Computed: true, Description: "Type id of automated test."},
		"build":                  testResultRefObject("Build associated with the test result."),
		"build_reference":        testResultBuildReferenceObject("Detailed reference to the build associated with the test result."),
		"comment":                schema.StringAttribute{Computed: true, Description: "Comment on the test result."},
		"completed_date":         schema.StringAttribute{Computed: true, Description: "Time the test execution completed (RFC3339, UTC)."},
		"computer_name":          schema.StringAttribute{Computed: true, Description: "Machine on which the test executed."},
		"configuration":          testResultRefObject("Test configuration of the result."),
		"created_date":           schema.StringAttribute{Computed: true, Description: "Time the test result was created (RFC3339, UTC)."},
		"custom_fields": schema.ListNestedAttribute{Computed: true, Description: "Additional properties of the test result.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"field_name": schema.StringAttribute{Computed: true, Description: "Field name."},
			"value":      schema.StringAttribute{Computed: true, Description: "Field value; a non-string value is JSON-encoded."},
		}}},
		"failing_since":     testResultFailingSinceObject(),
		"iteration_details": schema.ListNestedAttribute{Computed: true, Description: "Iteration details of a manual test result.", NestedObject: schema.NestedAttributeObject{Attributes: testResultIterationAttributes()}},
		"last_updated_by":   testResultIdentityObject("Identity that last updated the test result."),
		"last_updated_date": schema.StringAttribute{Computed: true, Description: "Time the test result was last updated (RFC3339, UTC)."},
		"owner":             testResultIdentityObject("Owner of the test."),
	}
}

// ── attr.Type lookups derived from the schema (defined once) ─────────────────

func testResultObjectType(a schema.SingleNestedAttribute) attr.Type { return a.GetType() }

func testResultListElemType(a schema.ListNestedAttribute) attr.Type {
	return a.GetType().(types.ListType).ElemType
}

// ── value helpers ────────────────────────────────────────────────────────────

func testResultTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func testResultInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func testResultUint64(v *uint64) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func testResultFloat(v *float64) types.Float64 {
	if v == nil {
		return types.Float64Null()
	}
	return types.Float64Value(*v)
}

// testResultObjectFrom converts a tfsdk-tagged struct into an object value of the
// given type, appending any conversion error to diags.
func testResultObjectFrom(ctx context.Context, diags *diag.Diagnostics, typ attr.Type, in any) types.Object {
	obj, d := types.ObjectValueFrom(ctx, typ.(types.ObjectType).AttrTypes, in)
	diags.Append(d...)
	return obj
}

func testResultListFrom[T any](ctx context.Context, diags *diag.Diagnostics, elem attr.Type, in []T) types.List {
	list, d := types.ListValueFrom(ctx, elem, in)
	diags.Append(d...)
	return list
}

// ── nested value models ──────────────────────────────────────────────────────

type testResultRefModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

type testResultIdentityModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	UniqueName  types.String `tfsdk:"unique_name"`
	Descriptor  types.String `tfsdk:"descriptor"`
}

type testResultBuildReferenceModel struct {
	ID           types.Int64  `tfsdk:"id"`
	BranchName   types.String `tfsdk:"branch_name"`
	BuildSystem  types.String `tfsdk:"build_system"`
	DefinitionID types.Int64  `tfsdk:"definition_id"`
	Number       types.String `tfsdk:"number"`
	RepositoryID types.String `tfsdk:"repository_id"`
	URI          types.String `tfsdk:"uri"`
}

type testResultFailingSinceReleaseModel struct {
	ID                        types.Int64  `tfsdk:"id"`
	Name                      types.String `tfsdk:"name"`
	Attempt                   types.Int64  `tfsdk:"attempt"`
	CreationDate              types.String `tfsdk:"creation_date"`
	DefinitionID              types.Int64  `tfsdk:"definition_id"`
	EnvironmentCreationDate   types.String `tfsdk:"environment_creation_date"`
	EnvironmentDefinitionID   types.Int64  `tfsdk:"environment_definition_id"`
	EnvironmentDefinitionName types.String `tfsdk:"environment_definition_name"`
	EnvironmentID             types.Int64  `tfsdk:"environment_id"`
	EnvironmentName           types.String `tfsdk:"environment_name"`
}

type testResultFailingSinceModel struct {
	Build   types.Object `tfsdk:"build"`
	Date    types.String `tfsdk:"date"`
	Release types.Object `tfsdk:"release"`
}

type testResultCustomFieldModel struct {
	FieldName types.String `tfsdk:"field_name"`
	Value     types.String `tfsdk:"value"`
}

type testResultActionResultModel struct {
	ActionPath         types.String  `tfsdk:"action_path"`
	IterationID        types.Int64   `tfsdk:"iteration_id"`
	StepIdentifier     types.String  `tfsdk:"step_identifier"`
	Outcome            types.String  `tfsdk:"outcome"`
	ErrorMessage       types.String  `tfsdk:"error_message"`
	Comment            types.String  `tfsdk:"comment"`
	DurationInMs       types.Float64 `tfsdk:"duration_in_ms"`
	StartedDate        types.String  `tfsdk:"started_date"`
	CompletedDate      types.String  `tfsdk:"completed_date"`
	SharedStepID       types.Int64   `tfsdk:"shared_step_id"`
	SharedStepRevision types.Int64   `tfsdk:"shared_step_revision"`
}

type testResultParameterModel struct {
	ParameterName  types.String `tfsdk:"parameter_name"`
	Value          types.String `tfsdk:"value"`
	ActionPath     types.String `tfsdk:"action_path"`
	IterationID    types.Int64  `tfsdk:"iteration_id"`
	StepIdentifier types.String `tfsdk:"step_identifier"`
}

type testResultIterationAttachmentModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Size        types.Int64  `tfsdk:"size"`
	ActionPath  types.String `tfsdk:"action_path"`
	IterationID types.Int64  `tfsdk:"iteration_id"`
}

type testResultIterationModel struct {
	ID            types.Int64   `tfsdk:"id"`
	Comment       types.String  `tfsdk:"comment"`
	Outcome       types.String  `tfsdk:"outcome"`
	ErrorMessage  types.String  `tfsdk:"error_message"`
	DurationInMs  types.Float64 `tfsdk:"duration_in_ms"`
	StartedDate   types.String  `tfsdk:"started_date"`
	CompletedDate types.String  `tfsdk:"completed_date"`
	ActionResults types.List    `tfsdk:"action_results"`
	Parameters    types.List    `tfsdk:"parameters"`
	Attachments   types.List    `tfsdk:"attachments"`
}

// ── flatten ──────────────────────────────────────────────────────────────────

func testResultFlattenRef(ctx context.Context, diags *diag.Diagnostics, r *test.ShallowReference) types.Object {
	typ := testResultObjectType(testResultRefObject(""))
	if r == nil {
		return types.ObjectNull(typ.(types.ObjectType).AttrTypes)
	}
	return testResultObjectFrom(ctx, diags, typ, testResultRefModel{
		ID:   types.StringPointerValue(r.Id),
		Name: types.StringPointerValue(r.Name),
	})
}

func testResultFlattenRefList(ctx context.Context, diags *diag.Diagnostics, refs *[]test.ShallowReference) types.List {
	elem := testResultObjectType(testResultRefObject(""))
	if refs == nil {
		return types.ListNull(elem)
	}
	out := make([]testResultRefModel, 0, len(*refs))
	for _, r := range *refs {
		out = append(out, testResultRefModel{ID: types.StringPointerValue(r.Id), Name: types.StringPointerValue(r.Name)})
	}
	return testResultListFrom(ctx, diags, elem, out)
}

func testResultFlattenIdentity(ctx context.Context, diags *diag.Diagnostics, id *webapi.IdentityRef) types.Object {
	typ := testResultObjectType(testResultIdentityObject(""))
	if id == nil {
		return types.ObjectNull(typ.(types.ObjectType).AttrTypes)
	}
	return testResultObjectFrom(ctx, diags, typ, testResultIdentityModel{
		ID:          types.StringPointerValue(id.Id),
		DisplayName: types.StringPointerValue(id.DisplayName),
		UniqueName:  types.StringPointerValue(id.UniqueName),
		Descriptor:  types.StringPointerValue(id.Descriptor),
	})
}

func testResultFlattenBuildReference(ctx context.Context, diags *diag.Diagnostics, b *test.BuildReference) types.Object {
	typ := testResultObjectType(testResultBuildReferenceObject(""))
	if b == nil {
		return types.ObjectNull(typ.(types.ObjectType).AttrTypes)
	}
	return testResultObjectFrom(ctx, diags, typ, testResultBuildReferenceModel{
		ID:           testResultInt(b.Id),
		BranchName:   types.StringPointerValue(b.BranchName),
		BuildSystem:  types.StringPointerValue(b.BuildSystem),
		DefinitionID: testResultInt(b.DefinitionId),
		Number:       types.StringPointerValue(b.Number),
		RepositoryID: types.StringPointerValue(b.RepositoryId),
		URI:          types.StringPointerValue(b.Uri),
	})
}

func testResultFlattenFailingSince(ctx context.Context, diags *diag.Diagnostics, f *test.FailingSince) types.Object {
	failingSinceType := testResultObjectType(testResultFailingSinceObject())
	if f == nil {
		return types.ObjectNull(failingSinceType.(types.ObjectType).AttrTypes)
	}
	releaseType := testResultObjectType(schema.SingleNestedAttribute{Computed: true, Attributes: testResultFailingSinceReleaseAttributes()})
	release := types.ObjectNull(releaseType.(types.ObjectType).AttrTypes)
	if r := f.Release; r != nil {
		release = testResultObjectFrom(ctx, diags, releaseType, testResultFailingSinceReleaseModel{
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
		})
	}
	return testResultObjectFrom(ctx, diags, failingSinceType, testResultFailingSinceModel{
		Build:   testResultFlattenBuildReference(ctx, diags, f.Build),
		Date:    testResultTime(f.Date),
		Release: release,
	})
}

// testResultCustomFieldValue renders a custom field value: strings verbatim,
// anything else as JSON.
func testResultCustomFieldValue(v interface{}) (types.String, error) {
	switch val := v.(type) {
	case nil:
		return types.StringNull(), nil
	case string:
		return types.StringValue(val), nil
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return types.StringNull(), fmt.Errorf("encoding custom field value: %w", err)
		}
		return types.StringValue(string(b)), nil
	}
}

func testResultFlattenCustomFields(ctx context.Context, diags *diag.Diagnostics, fields *[]test.CustomTestField) types.List {
	elem := testResultListElemType(schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"field_name": schema.StringAttribute{},
		"value":      schema.StringAttribute{},
	}}})
	if fields == nil {
		return types.ListNull(elem)
	}
	out := make([]testResultCustomFieldModel, 0, len(*fields))
	for _, f := range *fields {
		value, err := testResultCustomFieldValue(f.Value)
		if err != nil {
			diags.AddError("Invalid custom field value", err.Error())
			continue
		}
		out = append(out, testResultCustomFieldModel{FieldName: types.StringPointerValue(f.FieldName), Value: value})
	}
	return testResultListFrom(ctx, diags, elem, out)
}

func testResultFlattenActionResults(ctx context.Context, diags *diag.Diagnostics, in *[]test.TestActionResultModel) types.List {
	elem := testResultListElemType(schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: testResultActionResultAttributes()}})
	if in == nil {
		return types.ListNull(elem)
	}
	out := make([]testResultActionResultModel, 0, len(*in))
	for _, a := range *in {
		m := testResultActionResultModel{
			ActionPath:         types.StringPointerValue(a.ActionPath),
			IterationID:        testResultInt(a.IterationId),
			StepIdentifier:     types.StringPointerValue(a.StepIdentifier),
			Outcome:            types.StringPointerValue(a.Outcome),
			ErrorMessage:       types.StringPointerValue(a.ErrorMessage),
			Comment:            types.StringPointerValue(a.Comment),
			DurationInMs:       testResultFloat(a.DurationInMs),
			StartedDate:        testResultTime(a.StartedDate),
			CompletedDate:      testResultTime(a.CompletedDate),
			SharedStepID:       types.Int64Null(),
			SharedStepRevision: types.Int64Null(),
		}
		if a.SharedStepModel != nil {
			m.SharedStepID = testResultInt(a.SharedStepModel.Id)
			m.SharedStepRevision = testResultInt(a.SharedStepModel.Revision)
		}
		out = append(out, m)
	}
	return testResultListFrom(ctx, diags, elem, out)
}

func testResultFlattenParameters(ctx context.Context, diags *diag.Diagnostics, in *[]test.TestResultParameterModel) types.List {
	elem := testResultListElemType(schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: testResultParameterAttributes()}})
	if in == nil {
		return types.ListNull(elem)
	}
	out := make([]testResultParameterModel, 0, len(*in))
	for _, p := range *in {
		out = append(out, testResultParameterModel{
			ParameterName:  types.StringPointerValue(p.ParameterName),
			Value:          types.StringPointerValue(p.Value),
			ActionPath:     types.StringPointerValue(p.ActionPath),
			IterationID:    testResultInt(p.IterationId),
			StepIdentifier: types.StringPointerValue(p.StepIdentifier),
		})
	}
	return testResultListFrom(ctx, diags, elem, out)
}

func testResultFlattenIterationAttachments(ctx context.Context, diags *diag.Diagnostics, in *[]test.TestCaseResultAttachmentModel) types.List {
	elem := testResultListElemType(schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: testResultIterationAttachmentAttributes()}})
	if in == nil {
		return types.ListNull(elem)
	}
	out := make([]testResultIterationAttachmentModel, 0, len(*in))
	for _, a := range *in {
		out = append(out, testResultIterationAttachmentModel{
			ID:          testResultInt(a.Id),
			Name:        types.StringPointerValue(a.Name),
			Size:        testResultUint64(a.Size),
			ActionPath:  types.StringPointerValue(a.ActionPath),
			IterationID: testResultInt(a.IterationId),
		})
	}
	return testResultListFrom(ctx, diags, elem, out)
}

func testResultFlattenIterations(ctx context.Context, diags *diag.Diagnostics, in *[]test.TestIterationDetailsModel) types.List {
	elem := testResultListElemType(schema.ListNestedAttribute{NestedObject: schema.NestedAttributeObject{Attributes: testResultIterationAttributes()}})
	if in == nil {
		return types.ListNull(elem)
	}
	out := make([]testResultIterationModel, 0, len(*in))
	for _, it := range *in {
		out = append(out, testResultIterationModel{
			ID:            testResultInt(it.Id),
			Comment:       types.StringPointerValue(it.Comment),
			Outcome:       types.StringPointerValue(it.Outcome),
			ErrorMessage:  types.StringPointerValue(it.ErrorMessage),
			DurationInMs:  testResultFloat(it.DurationInMs),
			StartedDate:   testResultTime(it.StartedDate),
			CompletedDate: testResultTime(it.CompletedDate),
			ActionResults: testResultFlattenActionResults(ctx, diags, it.ActionResults),
			Parameters:    testResultFlattenParameters(ctx, diags, it.Parameters),
			Attachments:   testResultFlattenIterationAttachments(ctx, diags, it.Attachments),
		})
	}
	return testResultListFrom(ctx, diags, elem, out)
}

// testResultFlattenDetail maps the additional TestCaseResult fields onto the
// data source model.
func testResultFlattenDetail(ctx context.Context, model *testResultDataModel, result *test.TestCaseResult) diag.Diagnostics {
	var diags diag.Diagnostics
	model.AfnStripID = testResultInt(result.AfnStripId)
	model.Area = testResultFlattenRef(ctx, &diags, result.Area)
	model.AssociatedBugs = testResultFlattenRefList(ctx, &diags, result.AssociatedBugs)
	model.AutomatedTestID = types.StringPointerValue(result.AutomatedTestId)
	model.AutomatedTestName = types.StringPointerValue(result.AutomatedTestName)
	model.AutomatedTestStorage = types.StringPointerValue(result.AutomatedTestStorage)
	model.AutomatedTestType = types.StringPointerValue(result.AutomatedTestType)
	model.AutomatedTestTypeID = types.StringPointerValue(result.AutomatedTestTypeId)
	model.Build = testResultFlattenRef(ctx, &diags, result.Build)
	model.BuildReference = testResultFlattenBuildReference(ctx, &diags, result.BuildReference)
	model.Comment = types.StringPointerValue(result.Comment)
	model.CompletedDate = testResultTime(result.CompletedDate)
	model.ComputerName = types.StringPointerValue(result.ComputerName)
	model.Configuration = testResultFlattenRef(ctx, &diags, result.Configuration)
	model.CreatedDate = testResultTime(result.CreatedDate)
	model.CustomFields = testResultFlattenCustomFields(ctx, &diags, result.CustomFields)
	model.FailingSince = testResultFlattenFailingSince(ctx, &diags, result.FailingSince)
	model.IterationDetails = testResultFlattenIterations(ctx, &diags, result.IterationDetails)
	model.LastUpdatedBy = testResultFlattenIdentity(ctx, &diags, result.LastUpdatedBy)
	model.LastUpdatedDate = testResultTime(result.LastUpdatedDate)
	model.Owner = testResultFlattenIdentity(ctx, &diags, result.Owner)
	return diags
}
