//go:build all || test_09

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// test09LookupsFake is a testlookups.Client answering fixed lists.
type test09LookupsFake struct {
	failureTypes []test.TestFailureType
	states       []test.TestResolutionState
	err          error
	project      string
}

func (f *test09LookupsFake) GetFailureTypes(_ context.Context, project string) ([]test.TestFailureType, error) {
	f.project = project
	return f.failureTypes, f.err
}

func (f *test09LookupsFake) GetResolutionStates(_ context.Context, project string) ([]test.TestResolutionState, error) {
	f.project = project
	return f.states, f.err
}

func test09LookupsClient(f *test09LookupsFake) *client.AggregatedClient {
	return &client.AggregatedClient{TestLookupsClient: f, Ctx: context.Background()}
}

func test09LookupElems(t *testing.T, list types.List) (ids []int64, names []string) {
	t.Helper()
	for _, e := range list.Elements() {
		obj, ok := e.(types.Object)
		require.True(t, ok)
		attrs := obj.Attributes()
		ids = append(ids, attrs["id"].(types.Int64).ValueInt64())
		names = append(names, attrs["name"].(types.String).ValueString())
	}
	return ids, names
}

func TestUnitTestFailureTypesDataSource_Schema(t *testing.T) {
	ds := NewTestFailureTypesDataSource()
	meta := datasource.MetadataResponse{}
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_failure_types", meta.TypeName)

	s := datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &s)
	require.False(t, s.Diagnostics.HasError())
	assert.True(t, s.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, s.Schema.Attributes["failure_types"].IsComputed())
	assert.True(t, s.Schema.Attributes["id"].IsComputed())
}

func TestUnitTestFailureTypesDataSource_ReadListsTheTypes(t *testing.T) {
	fake := &test09LookupsFake{failureTypes: []test.TestFailureType{
		{Id: converter.Int(0), Name: converter.String("None")},
		{Id: converter.Int(2), Name: converter.String("New Issue")},
	}}
	ds := &TestFailureTypesDataSource{client: test09LookupsClient(fake)}

	var out testFailureTypesDataModel
	resp := test09DataRead(t, ds, &testFailureTypesDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("Fabrikam"),
		FailureTypes: types.ListNull(types.ObjectType{AttrTypes: testFailureTypesAttrTypes}),
	}, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam", fake.project)
	assert.Equal(t, "Fabrikam", out.ID.ValueString())
	ids, names := test09LookupElems(t, out.FailureTypes)
	assert.Equal(t, []int64{0, 2}, ids)
	assert.Equal(t, []string{"None", "New Issue"}, names)
}

func TestUnitTestFailureTypesDataSource_ReadEmptyIsAnEmptyList(t *testing.T) {
	ds := &TestFailureTypesDataSource{client: test09LookupsClient(&test09LookupsFake{})}
	var out testFailureTypesDataModel
	resp := test09DataRead(t, ds, &testFailureTypesDataModel{
		ProjectID:    types.StringValue("Fabrikam"),
		FailureTypes: types.ListNull(types.ObjectType{AttrTypes: testFailureTypesAttrTypes}),
		ID:           types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.FailureTypes.IsNull())
	assert.Empty(t, out.FailureTypes.Elements())
}

func TestUnitTestFailureTypesDataSource_ReadReturnsTheAPIError(t *testing.T) {
	ds := &TestFailureTypesDataSource{client: test09LookupsClient(&test09LookupsFake{err: errors.New("boom")})}
	var out testFailureTypesDataModel
	resp := test09DataRead(t, ds, &testFailureTypesDataModel{
		ProjectID:    types.StringValue("Fabrikam"),
		FailureTypes: types.ListNull(types.ObjectType{AttrTypes: testFailureTypesAttrTypes}),
		ID:           types.StringNull(),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitTestResolutionStatesDataSource_Schema(t *testing.T) {
	ds := NewTestResolutionStatesDataSource()
	meta := datasource.MetadataResponse{}
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_resolution_states", meta.TypeName)

	s := datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &s)
	require.False(t, s.Diagnostics.HasError())
	assert.True(t, s.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, s.Schema.Attributes["resolution_states"].IsComputed())
}

func TestUnitTestResolutionStatesDataSource_ReadListsTheStates(t *testing.T) {
	fake := &test09LookupsFake{states: []test.TestResolutionState{
		{Id: converter.Int(852), Name: converter.String("Configuration issue")},
		{Id: converter.Int(849), Name: converter.String("Needs investigation")},
	}}
	ds := &TestResolutionStatesDataSource{client: test09LookupsClient(fake)}

	var out testResolutionStatesDataModel
	resp := test09DataRead(t, ds, &testResolutionStatesDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("Fabrikam"),
		ResolutionStates: types.ListNull(types.ObjectType{AttrTypes: testResolutionStatesAttrTypes}),
	}, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam", fake.project)
	ids, names := test09LookupElems(t, out.ResolutionStates)
	assert.Equal(t, []int64{852, 849}, ids)
	assert.Equal(t, []string{"Configuration issue", "Needs investigation"}, names)
}

func TestUnitTestResolutionStatesDataSource_ReadReturnsTheAPIError(t *testing.T) {
	ds := &TestResolutionStatesDataSource{client: test09LookupsClient(&test09LookupsFake{err: errors.New("denied")})}
	var out testResolutionStatesDataModel
	resp := test09DataRead(t, ds, &testResolutionStatesDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("Fabrikam"),
		ResolutionStates: types.ListNull(types.ObjectType{AttrTypes: testResolutionStatesAttrTypes}),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}
