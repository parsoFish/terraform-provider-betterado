//go:build all || resource_test_failure_type

package testplan

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// testFailureTypeFake is an in-memory testresults client: the project's list
// reports whatever listResponses hands out, one entry per GetFailureTypes call
// (the last entry repeats), so a lagging list can be simulated.
type testFailureTypeFake struct {
	testresults.Client
	createReply   *test.TestFailureType
	createErr     error
	createdName   string
	listResponses [][]test.TestFailureType
	listErr       error
	listCalls     int
	deleteErr     error
	deletedID     int
}

func (f *testFailureTypeFake) CreateFailureType(_ context.Context, args testresults.CreateFailureTypeArgs) (*test.TestFailureType, error) {
	if args.TestResultFailureType != nil && args.TestResultFailureType.Name != nil {
		f.createdName = *args.TestResultFailureType.Name
	}
	return f.createReply, f.createErr
}

func (f *testFailureTypeFake) GetFailureTypes(_ context.Context, _ testresults.GetFailureTypesArgs) (*[]test.TestFailureType, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	i := f.listCalls
	if i >= len(f.listResponses) {
		i = len(f.listResponses) - 1
	}
	f.listCalls++
	if i < 0 {
		empty := []test.TestFailureType{}
		return &empty, nil
	}
	return &f.listResponses[i], nil
}

func (f *testFailureTypeFake) DeleteFailureType(_ context.Context, args testresults.DeleteFailureTypeArgs) error {
	if args.FailureTypeId != nil {
		f.deletedID = *args.FailureTypeId
	}
	return f.deleteErr
}

func newTestFailureTypeResourceFor(fake *testFailureTypeFake) *TestFailureTypeResource {
	return &TestFailureTypeResource{
		client:         &client.AggregatedClient{TestResultsClient: fake, Ctx: context.Background()},
		settleTimeout:  200 * time.Millisecond,
		settleInterval: 10 * time.Millisecond,
	}
}

func testFailureTypeSchema(t *testing.T) tfsdk.State {
	t.Helper()
	var resp resource.SchemaResponse
	NewTestFailureTypeResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() must not emit diagnostics: %v", resp.Diagnostics)
	return tfsdk.State{Schema: resp.Schema}
}

func testFailureTypeRaw(t *testing.T, id, project, name interface{}) tftypes.Value {
	t.Helper()
	st := testFailureTypeSchema(t)
	return tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
		"id":         tftypes.NewValue(tftypes.String, id),
		"project_id": tftypes.NewValue(tftypes.String, project),
		"name":       tftypes.NewValue(tftypes.String, name),
	})
}

func testFailureTypeCreate(t *testing.T, r *TestFailureTypeResource, project, name string) *resource.CreateResponse {
	t.Helper()
	st := testFailureTypeSchema(t)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: st.Schema, Raw: testFailureTypeRaw(t, tftypes.UnknownValue, project, name)}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: st.Schema, Raw: tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), req, resp)
	return resp
}

func TestUnitTestFailureType_Schema(t *testing.T) {
	ctx := context.Background()
	r := NewTestFailureTypeResource()

	var meta resource.MetadataResponse
	r.Metadata(ctx, resource.MetadataRequest{}, &meta)
	assert.Equal(t, "betterado_test_failure_type", meta.TypeName)

	var resp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() must not emit diagnostics: %v", resp.Diagnostics)
	for _, attr := range []string{"id", "project_id", "name"} {
		_, ok := resp.Schema.Attributes[attr]
		assert.True(t, ok, "attribute %q must exist", attr)
	}
	require.NotNil(t, resp.Schema.Attributes["name"])
	assert.True(t, resp.Schema.Attributes["name"].IsRequired())
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())
}

// TestUnitTestFailureType_CreateTrustsTheWriteResponseAndWaitsForTheList covers the
// stale-read case: the list does not show the new failure type for the first calls.
func TestUnitTestFailureType_CreateTrustsTheWriteResponseAndWaitsForTheList(t *testing.T) {
	fake := &testFailureTypeFake{
		createReply: &test.TestFailureType{Id: converter.Int(7), Name: converter.String("Flaky Network")},
		listResponses: [][]test.TestFailureType{
			{{Id: converter.Int(0), Name: converter.String("None")}},
			{{Id: converter.Int(0), Name: converter.String("None")}},
			{{Id: converter.Int(0), Name: converter.String("None")}, {Id: converter.Int(7), Name: converter.String("Flaky Network")}},
		},
	}
	resp := testFailureTypeCreate(t, newTestFailureTypeResourceFor(fake), "proj-1", "Flaky Network")

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Flaky Network", fake.createdName)
	assert.Equal(t, 3, fake.listCalls, "Create must keep listing until the new type shows")

	var model testFailureTypeModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "7", model.ID.ValueString())
	assert.Equal(t, "proj-1", model.ProjectID.ValueString())
	assert.Equal(t, "Flaky Network", model.Name.ValueString())
}

func TestUnitTestFailureType_CreateFailsClearlyWhenTheListNeverShowsTheType(t *testing.T) {
	fake := &testFailureTypeFake{
		createReply:   &test.TestFailureType{Id: converter.Int(7), Name: converter.String("Ghost")},
		listResponses: [][]test.TestFailureType{{{Id: converter.Int(0), Name: converter.String("None")}}},
	}
	resp := testFailureTypeCreate(t, newTestFailureTypeResourceFor(fake), "proj-1", "Ghost")

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "failure type 7 was created but is not listed")
}

func TestUnitTestFailureType_CreateReportsAPIErrorsAndMissingIDs(t *testing.T) {
	failing := &testFailureTypeFake{createErr: errors.New("boom")}
	resp := testFailureTypeCreate(t, newTestFailureTypeResourceFor(failing), "proj-1", "x")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	noID := &testFailureTypeFake{createReply: &test.TestFailureType{Name: converter.String("x")}}
	resp = testFailureTypeCreate(t, newTestFailureTypeResourceFor(noID), "proj-1", "x")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no failure type id")
}

func testFailureTypeRead(t *testing.T, r *TestFailureTypeResource) *resource.ReadResponse {
	t.Helper()
	st := testFailureTypeSchema(t)
	state := tfsdk.State{Schema: st.Schema, Raw: testFailureTypeRaw(t, "7", "proj-1", "Old Name")}
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func TestUnitTestFailureType_ReadRefreshesTheNameFromTheList(t *testing.T) {
	fake := &testFailureTypeFake{listResponses: [][]test.TestFailureType{{{Id: converter.Int(7), Name: converter.String("Renamed")}}}}
	resp := testFailureTypeRead(t, newTestFailureTypeResourceFor(fake))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model testFailureTypeModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Renamed", model.Name.ValueString())
}

func TestUnitTestFailureType_ReadRemovesAFailureTypeTheListNoLongerHolds(t *testing.T) {
	fake := &testFailureTypeFake{listResponses: [][]test.TestFailureType{{{Id: converter.Int(0), Name: converter.String("None")}}}}
	resp := testFailureTypeRead(t, newTestFailureTypeResourceFor(fake))

	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a type missing from the list means deleted outside Terraform")
}

func TestUnitTestFailureType_ReadSurfacesOtherErrors(t *testing.T) {
	fake := &testFailureTypeFake{listErr: errors.New("service unavailable")}
	resp := testFailureTypeRead(t, newTestFailureTypeResourceFor(fake))

	require.True(t, resp.Diagnostics.HasError(), "a non-404 error must never be treated as gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestUnitTestFailureType_ReadTreats404AsGone(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("gone")}
	fake := &testFailureTypeFake{listErr: notFound}
	resp := testFailureTypeRead(t, newTestFailureTypeResourceFor(fake))

	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestUnitTestFailureType_Delete(t *testing.T) {
	st := testFailureTypeSchema(t)
	state := tfsdk.State{Schema: st.Schema, Raw: testFailureTypeRaw(t, "7", "proj-1", "x")}

	ok := &testFailureTypeFake{}
	resp := &resource.DeleteResponse{State: state}
	newTestFailureTypeResourceFor(ok).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.Equal(t, 7, ok.deletedID)

	gone := &testFailureTypeFake{deleteErr: azuredevops.WrappedError{StatusCode: converter.Int(404)}}
	resp = &resource.DeleteResponse{State: state}
	newTestFailureTypeResourceFor(gone).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "deleting what is already gone is not an error")

	broken := &testFailureTypeFake{deleteErr: errors.New("denied")}
	resp = &resource.DeleteResponse{State: state}
	newTestFailureTypeResourceFor(broken).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitTestFailureType_ImportState(t *testing.T) {
	st := testFailureTypeSchema(t)
	r := NewTestFailureTypeResource().(*TestFailureTypeResource)

	newResp := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{State: tfsdk.State{Schema: st.Schema, Raw: tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), nil)}}
	}

	resp := newResp()
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "proj-1/7"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model testFailureTypeModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj-1", model.ProjectID.ValueString())
	assert.Equal(t, "7", model.ID.ValueString())

	for _, bad := range []string{"", "7", "proj-1/", "/7", "proj-1/abc"} {
		resp = newResp()
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}
