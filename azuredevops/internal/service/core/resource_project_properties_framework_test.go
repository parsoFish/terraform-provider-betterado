//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func projectPropertiesTestResource(t *testing.T) (*ProjectPropertiesResource, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &ProjectPropertiesResource{client: &client.AggregatedClient{CoreClient: mock, Ctx: context.Background()}}, mock
}

func projectPropertiesTestSchema(t *testing.T) tfsdk.State {
	t.Helper()
	schemaResp := &resource.SchemaResponse{}
	NewProjectPropertiesResource().Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	return tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
}

// projectPropertiesTestModel returns the model holding the given properties.
func projectPropertiesTestModel(props map[string]string) projectPropertiesModel {
	elems := map[string]attr.Value{}
	for k, v := range props {
		elems[k] = types.StringValue(v)
	}
	return projectPropertiesModel{
		ID:         types.StringValue(testProjectID.String()),
		ProjectID:  types.StringValue(testProjectID.String()),
		Properties: types.MapValueMust(types.StringType, elems),
	}
}

func projectPropertiesTestRaw(t *testing.T, model projectPropertiesModel) tfsdk.State {
	t.Helper()
	state := projectPropertiesTestSchema(t)
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func projectPropertiesTestList(props map[string]interface{}) *[]adocore.ProjectProperty {
	out := make([]adocore.ProjectProperty, 0, len(props))
	for k, v := range props {
		out = append(out, adocore.ProjectProperty{Name: converter.String(k), Value: v})
	}
	return &out
}

func TestProjectPropertiesPatch(t *testing.T) {
	t.Parallel()
	ops := projectPropertiesPatch(
		map[string]string{"keep": "1", "change": "old", "drop": "x"},
		map[string]string{"keep": "1", "change": "new", "fresh": "y"},
	)
	require.Len(t, ops, 3)
	assert.Equal(t, webapi.OperationValues.Remove, *ops[0].Op)
	assert.Equal(t, "/drop", *ops[0].Path)
	assert.Equal(t, webapi.OperationValues.Add, *ops[1].Op)
	assert.Equal(t, "/change", *ops[1].Path)
	assert.Equal(t, "new", *ops[1].Value.(*string))
	assert.Equal(t, "/fresh", *ops[2].Path)

	assert.Empty(t, projectPropertiesPatch(map[string]string{"a": "1"}, map[string]string{"a": "1"}), "an unchanged property sends nothing")
}

func TestProjectPropertyValueString(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Scrum", projectPropertyValueString("Scrum"))
	assert.Equal(t, "9", projectPropertyValueString(float64(9)))
	assert.Equal(t, "1000000", projectPropertyValueString(float64(1000000)))
	assert.Equal(t, "true", projectPropertyValueString(true))
	assert.Equal(t, "", projectPropertyValueString(nil))
}

func TestProjectPropertiesSelect(t *testing.T) {
	t.Parallel()
	all := map[string]string{
		"System.ProcessTemplateType":        "x",
		projectTagsKeyPrefix + "tag":        "true",
		"custom.one":                        "1",
		"custom.two":                        "2",
		"System.Microsoft.TeamFoundation.X": "y",
	}
	assert.Equal(t, map[string]string{"custom.one": "1", "custom.two": "2"}, projectPropertiesSelect(all, types.MapNull(types.StringType)),
		"an import adopts the manageable properties only")

	managed := types.MapValueMust(types.StringType, map[string]attr.Value{"custom.one": types.StringValue("old"), "gone": types.StringValue("z")})
	assert.Equal(t, map[string]string{"custom.one": "1"}, projectPropertiesSelect(all, managed),
		"managed names the service no longer holds are absent, unmanaged ones are left alone")
}

func TestProjectPropertyNameValidator(t *testing.T) {
	t.Parallel()
	accepted := func(name string) bool {
		resp := &validator.StringResponse{}
		projectPropertyNameValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(name)}, resp)
		return !resp.Diagnostics.HasError()
	}
	for _, ok := range []string{"owner", "betterado.team-owner", "Custom.Key_1", "Systems.notreserved"} {
		assert.Truef(t, accepted(ok), "%q is accepted", ok)
	}
	for _, bad := range []string{"", "System.Foo", "system.foo", projectTagsKeyPrefix + "x", "a/b", "has space", "tab\tname"} {
		assert.Falsef(t, accepted(bad), "%q is rejected", bad)
	}
}

func TestProjectPropertiesResource_ReadKeepsOnlyManagedAndDetectsRemoval(t *testing.T) {
	t.Parallel()
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{
		"System.ProcessTemplateType": "x",
		"owner":                      "team-a",
		"unmanaged":                  "z",
	}), nil)
	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"owner": "stale", "removed": "gone"}))

	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got projectPropertiesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var props map[string]string
	require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"owner": "team-a"}, props)
}

func TestProjectPropertiesResource_ReadRemovesADeletedProject(t *testing.T) {
	t.Parallel()
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1"}))

	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestProjectPropertiesResource_ReadReturnsOtherErrors(t *testing.T) {
	t.Parallel()
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1"}))

	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestProjectPropertiesResource_DeleteRemovesTheManagedProperties(t *testing.T) {
	t.Parallel()
	r, mock := projectPropertiesTestResource(t)
	var sent []webapi.JsonPatchOperation
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.SetProjectPropertiesArgs) error {
		sent = *a.PatchDocument
		return nil
	})
	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1", "b": "2"}))

	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, sent, 2)
	for _, op := range sent {
		assert.Equal(t, webapi.OperationValues.Remove, *op.Op)
	}
}

func TestProjectPropertiesResource_DeleteToleratesADeletedProject(t *testing.T) {
	t.Parallel()
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(notFoundErr())
	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1"}))

	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// TestProjectPropertiesResource_CreateWaitsOutStaleReads covers the service
// answering the first reads after a write without the new property.
func TestProjectPropertiesResource_CreateWaitsOutStaleReads(t *testing.T) {
	previous := defaultProjectPropertiesConverge
	defaultProjectPropertiesConverge = teamConvergeConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 2}
	t.Cleanup(func() { defaultProjectPropertiesConverge = previous })

	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(nil)
	gomock.InOrder(
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{}), nil).Times(2),
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "stale"}), nil),
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "1"}), nil).Times(2),
	)

	plan := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1"}))
	resp := &resource.CreateResponse{State: projectPropertiesTestSchema(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestProjectPropertiesResource_UpdateSendsOnlyTheChanges(t *testing.T) {
	previous := defaultProjectPropertiesConverge
	defaultProjectPropertiesConverge = teamConvergeConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 1}
	t.Cleanup(func() { defaultProjectPropertiesConverge = previous })

	r, mock := projectPropertiesTestResource(t)
	var sent []webapi.JsonPatchOperation
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.SetProjectPropertiesArgs) error {
		sent = *a.PatchDocument
		return nil
	})
	gomock.InOrder(
		// the removed property is still listed on the first read
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "2", "b": "1"}), nil),
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "2"}), nil),
	)

	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1", "b": "1"}))
	plan := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "2"}))
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{State: state, Plan: tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, sent, 2)
	assert.Equal(t, "/b", *sent[0].Path)
	assert.Equal(t, webapi.OperationValues.Remove, *sent[0].Op)
	assert.Equal(t, "/a", *sent[1].Path)
}

func TestProjectPropertiesResource_Import(t *testing.T) {
	t.Parallel()
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{
		"System.ProcessTemplateType":  "x",
		projectTagsKeyPrefix + "tag":  "true",
		"owner":                       "team-a",
		"System.Microsoft.Team.Count": float64(9),
		"another":                     "b",
	}), nil)
	resp := &resource.ImportStateResponse{State: projectPropertiesTestSchema(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testProjectID.String()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got projectPropertiesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var props map[string]string
	require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"owner": "team-a", "another": "b"}, props)
	assert.Equal(t, testProjectID.String(), got.ID.ValueString())

	bad := &resource.ImportStateResponse{State: projectPropertiesTestSchema(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-a-uuid"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestWaitForProjectProperties(t *testing.T) {
	t.Parallel()
	cfg := teamConvergeConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	err := waitForProjectProperties(context.Background(), map[string]string{"a": "1"}, nil,
		func() (map[string]string, error) { return map[string]string{}, nil }, cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not show the written properties")

	assert.False(t, projectPropertiesShow(map[string]string{"a": "1", "b": "2"}, map[string]string{"a": "1"}, []string{"b"}), "a removed property is still listed")
	assert.True(t, projectPropertiesShow(map[string]string{"a": "1", "other": "2"}, map[string]string{"a": "1"}, []string{"b"}), "unmanaged properties are ignored")

	boom := errors.New("boom")
	assert.ErrorIs(t, waitForProjectProperties(context.Background(), nil, nil, func() (map[string]string, error) { return nil, boom }, cfg), boom)
}

func TestProjectPropertiesDataSource_Read(t *testing.T) {
	t.Parallel()
	schemaResp := &datasource.SchemaResponse{}
	NewProjectPropertiesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	rawType := schemaResp.Schema.Type().TerraformType(context.Background())

	configWith := func(keys types.Set) tfsdk.Config {
		st := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(rawType, nil)}
		model := projectPropertiesDataSourceModel{
			ID: types.StringNull(), ProjectID: types.StringValue(testProjectID.String()), Keys: keys,
			Properties: types.MapNull(types.StringType),
		}
		require.False(t, st.Set(context.Background(), &model).HasError())
		return tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}
	}

	t.Run("reads every property, rendering non-strings as text", func(t *testing.T) {
		mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
		ds := &ProjectPropertiesDataSource{client: &client.AggregatedClient{CoreClient: mock, Ctx: context.Background()}}
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetProjectPropertiesArgs) (*[]adocore.ProjectProperty, error) {
			assert.Nil(t, a.Keys, "no filter unless keys is set")
			return projectPropertiesTestList(map[string]interface{}{"System.Microsoft.TeamFoundation.Team.Count": float64(9), "owner": "a"}), nil
		})
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(rawType, nil)}}
		ds.Read(context.Background(), datasource.ReadRequest{Config: configWith(types.SetNull(types.StringType))}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got projectPropertiesDataSourceModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		var props map[string]string
		require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
		assert.Equal(t, map[string]string{"System.Microsoft.TeamFoundation.Team.Count": "9", "owner": "a"}, props)
	})

	t.Run("keys filter the request", func(t *testing.T) {
		mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
		ds := &ProjectPropertiesDataSource{client: &client.AggregatedClient{CoreClient: mock, Ctx: context.Background()}}
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.GetProjectPropertiesArgs) (*[]adocore.ProjectProperty, error) {
			require.NotNil(t, a.Keys)
			assert.Equal(t, []string{"owner*"}, *a.Keys)
			return projectPropertiesTestList(map[string]interface{}{"owner": "a"}), nil
		})
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(rawType, nil)}}
		keys := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("owner*")})
		ds.Read(context.Background(), datasource.ReadRequest{Config: configWith(keys)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("a missing project is an error", func(t *testing.T) {
		mock := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
		ds := &ProjectPropertiesDataSource{client: &client.AggregatedClient{CoreClient: mock, Ctx: context.Background()}}
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(rawType, nil)}}
		ds.Read(context.Background(), datasource.ReadRequest{Config: configWith(types.SetNull(types.StringType))}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}
