//go:build all || resource_test_extension_field

package testplan

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testextensionfields"
)

// testExtensionFieldFake is an in-memory extension field client: List hands out one
// entry of listResponses per call (the last repeats), so a lagging list can be simulated.
type testExtensionFieldFake struct {
	createReply   *test.CustomTestFieldDefinition
	createErr     error
	created       test.CustomTestFieldDefinition
	listResponses [][]test.CustomTestFieldDefinition
	listErr       error
	listCalls     int
	deleteErr     error
	deletedID     int
}

var _ testextensionfields.Client = (*testExtensionFieldFake)(nil)

func (f *testExtensionFieldFake) Create(_ context.Context, _ string, def test.CustomTestFieldDefinition) (*test.CustomTestFieldDefinition, error) {
	f.created = def
	return f.createReply, f.createErr
}

func (f *testExtensionFieldFake) List(_ context.Context, _ string, _ test.CustomTestFieldScope) ([]test.CustomTestFieldDefinition, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	i := f.listCalls
	if i >= len(f.listResponses) {
		i = len(f.listResponses) - 1
	}
	f.listCalls++
	if i < 0 {
		return nil, nil
	}
	return f.listResponses[i], nil
}

func (f *testExtensionFieldFake) Delete(_ context.Context, _ string, fieldID int) error {
	f.deletedID = fieldID
	return f.deleteErr
}

func testExtensionFieldDefinition(id int, name string) test.CustomTestFieldDefinition {
	fieldType := test.CustomTestFieldTypeValues.String
	scope := test.CustomTestFieldScopeValues.TestResult
	return test.CustomTestFieldDefinition{FieldId: converter.Int(id), FieldName: converter.String(name), FieldType: &fieldType, Scope: &scope}
}

func newTestExtensionFieldResourceFor(fake *testExtensionFieldFake) *TestExtensionFieldResource {
	return &TestExtensionFieldResource{
		client:         &client.AggregatedClient{TestExtensionFieldsClient: fake, Ctx: context.Background()},
		settleTimeout:  200 * time.Millisecond,
		settleInterval: 10 * time.Millisecond,
	}
}

func testExtensionFieldState(t *testing.T) tfsdk.State {
	t.Helper()
	var resp resource.SchemaResponse
	NewTestExtensionFieldResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() must not emit diagnostics: %v", resp.Diagnostics)
	return tfsdk.State{Schema: resp.Schema}
}

func testExtensionFieldRaw(t *testing.T, id interface{}, project, name, fieldType, scope string) tftypes.Value {
	t.Helper()
	st := testExtensionFieldState(t)
	return tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
		"id":         tftypes.NewValue(tftypes.String, id),
		"project_id": tftypes.NewValue(tftypes.String, project),
		"name":       tftypes.NewValue(tftypes.String, name),
		"type":       tftypes.NewValue(tftypes.String, fieldType),
		"scope":      tftypes.NewValue(tftypes.String, scope),
	})
}

func testExtensionFieldCreate(t *testing.T, r *TestExtensionFieldResource) *resource.CreateResponse {
	t.Helper()
	st := testExtensionFieldState(t)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: st.Schema, Raw: testExtensionFieldRaw(t, tftypes.UnknownValue, "proj-1", "Region", "string", "testResult")}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: st.Schema, Raw: tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), req, resp)
	return resp
}

func TestUnitTestExtensionField_Schema(t *testing.T) {
	ctx := context.Background()
	r := NewTestExtensionFieldResource()

	var meta resource.MetadataResponse
	r.Metadata(ctx, resource.MetadataRequest{}, &meta)
	assert.Equal(t, "betterado_test_extension_field", meta.TypeName)

	var resp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() must not emit diagnostics: %v", resp.Diagnostics)
	for _, attr := range []string{"id", "project_id", "name", "type", "scope"} {
		_, ok := resp.Schema.Attributes[attr]
		assert.True(t, ok, "attribute %q must exist", attr)
	}
	for _, required := range []string{"project_id", "name", "type", "scope"} {
		assert.True(t, resp.Schema.Attributes[required].IsRequired(), "%s must be required", required)
	}
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())
}

func TestUnitTestExtensionField_CreateSendsTheDefinitionAndTrustsTheWriteResponse(t *testing.T) {
	fake := &testExtensionFieldFake{
		createReply: func() *test.CustomTestFieldDefinition { d := testExtensionFieldDefinition(42, "Region"); return &d }(),
		listResponses: [][]test.CustomTestFieldDefinition{
			nil, // the list lags the write
			nil,
			{testExtensionFieldDefinition(42, "Region")},
		},
	}
	resp := testExtensionFieldCreate(t, newTestExtensionFieldResourceFor(fake))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Region", *fake.created.FieldName)
	assert.Equal(t, test.CustomTestFieldTypeValues.String, *fake.created.FieldType)
	assert.Equal(t, test.CustomTestFieldScopeValues.TestResult, *fake.created.Scope)
	assert.Equal(t, 3, fake.listCalls, "Create must keep listing until the new definition shows")

	var model testExtensionFieldModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "42", model.ID.ValueString())
	assert.Equal(t, "proj-1", model.ProjectID.ValueString())
	assert.Equal(t, "Region", model.Name.ValueString())
	assert.Equal(t, "string", model.Type.ValueString())
	assert.Equal(t, "testResult", model.Scope.ValueString())
}

func TestUnitTestExtensionField_CreateFailsClearlyWhenTheListNeverShowsTheField(t *testing.T) {
	d := testExtensionFieldDefinition(42, "Ghost")
	fake := &testExtensionFieldFake{createReply: &d, listResponses: [][]test.CustomTestFieldDefinition{nil}}
	resp := testExtensionFieldCreate(t, newTestExtensionFieldResourceFor(fake))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "test extension field 42 was created but is not listed")
}

func TestUnitTestExtensionField_CreateReportsAPIErrorsAndMissingIDs(t *testing.T) {
	resp := testExtensionFieldCreate(t, newTestExtensionFieldResourceFor(&testExtensionFieldFake{createErr: errors.New("boom")}))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	noID := &test.CustomTestFieldDefinition{FieldName: converter.String("Region")}
	resp = testExtensionFieldCreate(t, newTestExtensionFieldResourceFor(&testExtensionFieldFake{createReply: noID}))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no field id")
}

func testExtensionFieldRead(t *testing.T, r *TestExtensionFieldResource) *resource.ReadResponse {
	t.Helper()
	st := testExtensionFieldState(t)
	state := tfsdk.State{Schema: st.Schema, Raw: testExtensionFieldRaw(t, "42", "proj-1", "Region", "string", "testResult")}
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func TestUnitTestExtensionField_ReadRefreshesFromTheList(t *testing.T) {
	changed := testExtensionFieldDefinition(42, "Region")
	scope := test.CustomTestFieldScopeValues.All
	changed.Scope = &scope
	fake := &testExtensionFieldFake{listResponses: [][]test.CustomTestFieldDefinition{{testExtensionFieldDefinition(7, "Other"), changed}}}

	resp := testExtensionFieldRead(t, newTestExtensionFieldResourceFor(fake))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model testExtensionFieldModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "all", model.Scope.ValueString())
}

func TestUnitTestExtensionField_ReadRemovesAFieldTheListNoLongerHolds(t *testing.T) {
	fake := &testExtensionFieldFake{listResponses: [][]test.CustomTestFieldDefinition{{testExtensionFieldDefinition(7, "Other")}}}

	resp := testExtensionFieldRead(t, newTestExtensionFieldResourceFor(fake))
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a definition missing from the list means deleted outside Terraform")
}

func TestUnitTestExtensionField_ReadSurfacesOtherErrorsAndTreats404AsGone(t *testing.T) {
	resp := testExtensionFieldRead(t, newTestExtensionFieldResourceFor(&testExtensionFieldFake{listErr: errors.New("service unavailable")}))
	require.True(t, resp.Diagnostics.HasError(), "a non-404 error must never be treated as gone")
	assert.False(t, resp.State.Raw.IsNull())

	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("gone")}
	resp = testExtensionFieldRead(t, newTestExtensionFieldResourceFor(&testExtensionFieldFake{listErr: notFound}))
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestUnitTestExtensionField_Delete(t *testing.T) {
	st := testExtensionFieldState(t)
	state := tfsdk.State{Schema: st.Schema, Raw: testExtensionFieldRaw(t, "42", "proj-1", "Region", "string", "testResult")}
	run := func(fake *testExtensionFieldFake) *resource.DeleteResponse {
		resp := &resource.DeleteResponse{State: state}
		newTestExtensionFieldResourceFor(fake).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
		return resp
	}

	ok := &testExtensionFieldFake{}
	require.False(t, run(ok).Diagnostics.HasError())
	assert.Equal(t, 42, ok.deletedID)

	gone := &testExtensionFieldFake{deleteErr: azuredevops.WrappedError{StatusCode: converter.Int(404)}}
	require.False(t, run(gone).Diagnostics.HasError(), "deleting what is already gone is not an error")

	broken := &testExtensionFieldFake{deleteErr: errors.New("denied")}
	require.True(t, run(broken).Diagnostics.HasError())
}

func TestUnitTestExtensionField_ImportState(t *testing.T) {
	st := testExtensionFieldState(t)
	r := NewTestExtensionFieldResource().(*TestExtensionFieldResource)
	newResp := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{State: tfsdk.State{Schema: st.Schema, Raw: tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), nil)}}
	}

	resp := newResp()
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "proj-1/42"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model testExtensionFieldModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj-1", model.ProjectID.ValueString())
	assert.Equal(t, "42", model.ID.ValueString())

	for _, bad := range []string{"", "42", "proj-1/", "/42", "proj-1/abc"} {
		resp = newResp()
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

// TestUnitTestExtensionField_NameAndEnumValidators covers the values the schema accepts and
// rejects: the service refuses a name with anything other than letters.
func TestUnitTestExtensionField_NameAndEnumValidators(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestExtensionFieldResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())

	validate := func(attr, value string) bool {
		t.Helper()
		sa, ok := resp.Schema.Attributes[attr].(schema.StringAttribute)
		require.True(t, ok, "%s must be a string attribute", attr)
		for _, v := range sa.Validators {
			var out validator.StringResponse
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &out)
			if out.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}

	for _, ok := range []string{"Region", "region", "TestBrowserVersion"} {
		assert.True(t, validate("name", ok), "name %q must be accepted", ok)
	}
	for _, bad := range []string{"", "has space", "with-hyphen", "under_score", "digit1", "test-acc-p256-abc"} {
		assert.False(t, validate("name", bad), "name %q must be rejected", bad)
	}
	for _, ok := range []string{"bit", "dateTime", "int", "float", "string", "guid"} {
		assert.True(t, validate("type", ok), "type %q must be accepted", ok)
	}
	for _, bad := range []string{"", "text", "String", "integer"} {
		assert.False(t, validate("type", bad), "type %q must be rejected", bad)
	}
	for _, ok := range []string{"testRun", "testResult", "all"} {
		assert.True(t, validate("scope", ok), "scope %q must be accepted", ok)
	}
	for _, bad := range []string{"", "none", "Run", "TestRun"} {
		assert.False(t, validate("scope", bad), "scope %q must be rejected", bad)
	}
}
