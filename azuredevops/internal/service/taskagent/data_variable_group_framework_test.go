//go:build all || data_variable_group_framework

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func variableGroupDataSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewVariableGroupDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func newVariableGroupDataSource(t *testing.T) (*VariableGroupDataSource, *azdosdkmocks.MockTaskagentClient, *azdosdkmocks.MockBuildClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	taskMock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	buildMock := azdosdkmocks.NewMockBuildClient(ctrl)
	return &VariableGroupDataSource{client: &client.AggregatedClient{
		TaskAgentClient: taskMock,
		BuildClient:     buildMock,
		Ctx:             context.Background(),
	}}, taskMock, buildMock
}

// variableGroupDataConfig builds a data source config with project_id plus the given lookup keys.
func variableGroupDataConfig(t *testing.T, name *string, id *int64) tfsdk.Config {
	t.Helper()
	sch := variableGroupDataSchema(t)
	typ, ok := sch.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	set := map[string]tftypes.Value{"project_id": tftypes.NewValue(tftypes.String, testVGProjectID)}
	if name != nil {
		set["name"] = tftypes.NewValue(tftypes.String, *name)
	}
	if id != nil {
		set["variable_group_id"] = tftypes.NewValue(tftypes.Number, *id)
	}
	return tfsdk.Config{Schema: sch, Raw: objectOf(t, typ, set)}
}

func apiVariableGroup(id int, name string) taskagent.VariableGroup {
	return taskagent.VariableGroup{
		Id:        &id,
		Name:      converter.String(name),
		Variables: &map[string]interface{}{"k": map[string]interface{}{"value": "v", "isReadOnly": true}},
	}
}

func authorizedRefs(id string, authorized bool) *[]build.DefinitionResourceReference {
	return &[]build.DefinitionResourceReference{{Id: converter.String(id), Authorized: converter.Bool(authorized)}}
}

func readDataSource(t *testing.T, d *VariableGroupDataSource, cfg tfsdk.Config) (datasource.ReadResponse, variableGroupDataModel) {
	t.Helper()
	ctx := context.Background()
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: cfg.Schema, Raw: tftypes.NewValue(cfg.Schema.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, &resp)
	var model variableGroupDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &model).HasError())
	}
	return resp, model
}

func TestVariableGroupDataSource_ConfigValidators_exactlyOneLookupKey(t *testing.T) {
	ctx := context.Background()
	d := NewVariableGroupDataSource().(*VariableGroupDataSource)
	validators := d.ConfigValidators(ctx)
	require.NotEmpty(t, validators)

	run := func(name *string, id *int64) bool {
		resp := datasource.ValidateConfigResponse{}
		for _, v := range validators {
			v.ValidateDataSource(ctx, datasource.ValidateConfigRequest{Config: variableGroupDataConfig(t, name, id)}, &resp)
		}
		return resp.Diagnostics.HasError()
	}
	name, id := "grp", int64(5)
	assert.False(t, run(&name, nil), "name alone is valid")
	assert.False(t, run(nil, &id), "variable_group_id alone is valid")
	assert.True(t, run(&name, &id), "both lookup keys is invalid")
	assert.True(t, run(nil, nil), "no lookup key is invalid")
}

func TestVariableGroupDataSource_Schema_validators(t *testing.T) {
	sch := variableGroupDataSchema(t)

	projectID, ok := sch.Attributes["project_id"].(schema.StringAttribute)
	require.True(t, ok)
	assert.False(t, variableGroupRunStringValidators(projectID.Validators, testVGProjectID).HasError())
	assert.True(t, variableGroupRunStringValidators(projectID.Validators, "not-a-uuid").HasError(), "project_id must be a UUID")

	name, ok := sch.Attributes["name"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, name.Optional && name.Computed, "name is a lookup key and an output")
	assert.True(t, variableGroupRunStringValidators(name.Validators, "  ").HasError(), "a blank name must be rejected")
	assert.False(t, variableGroupRunStringValidators(name.Validators, "grp").HasError())

	_, ok = sch.Attributes["variable_group_id"].(schema.Int64Attribute)
	assert.True(t, ok, "variable_group_id lookup key")
}

// TestVariableGroupDataSource_Read_allowAccess is the defect test for allow_access
// being hard-coded to false.
func TestVariableGroupDataSource_Read_allowAccess(t *testing.T) {
	for _, authorized := range []bool{true, false} {
		d, taskMock, buildMock := newVariableGroupDataSource(t)
		vg := apiVariableGroup(9, "grp")
		taskMock.EXPECT().GetVariableGroups(gomock.Any(), gomock.Any()).Return(&[]taskagent.VariableGroup{vg}, nil)
		buildMock.EXPECT().GetProjectResources(gomock.Any(), gomock.Any()).Return(authorizedRefs("9", authorized), nil)

		name := "grp"
		resp, model := readDataSource(t, d, variableGroupDataConfig(t, &name, nil))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, authorized, model.AllowAccess.ValueBool())
		assert.Equal(t, int64(9), model.VariableGroupID.ValueInt64())
		assert.Equal(t, "Vsts", model.Type.ValueString())
	}
}

func TestVariableGroupDataSource_Read_allowAccessFailureIsReported(t *testing.T) {
	d, taskMock, buildMock := newVariableGroupDataSource(t)
	vg := apiVariableGroup(9, "grp")
	taskMock.EXPECT().GetVariableGroups(gomock.Any(), gomock.Any()).Return(&[]taskagent.VariableGroup{vg}, nil)
	buildMock.EXPECT().GetProjectResources(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	name := "grp"
	resp, _ := readDataSource(t, d, variableGroupDataConfig(t, &name, nil))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestVariableGroupDataSource_Read_byID(t *testing.T) {
	d, taskMock, buildMock := newVariableGroupDataSource(t)
	vg := apiVariableGroup(12, "found-by-id")
	vg.Variables = &map[string]interface{}{"k": map[string]interface{}{"value": "v", "isReadOnly": true}}
	taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetVariableGroupArgs) (*taskagent.VariableGroup, error) {
			assert.Equal(t, 12, *args.GroupId)
			assert.Equal(t, testVGProjectID, *args.Project)
			return &vg, nil
		},
	)
	buildMock.EXPECT().GetProjectResources(gomock.Any(), gomock.Any()).Return(authorizedRefs("12", true), nil)

	id := int64(12)
	resp, model := readDataSource(t, d, variableGroupDataConfig(t, nil, &id))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "found-by-id", model.Name.ValueString())
	assert.Equal(t, "12", model.ID.ValueString())

	var vars []variableModel
	require.False(t, model.Variable.ElementsAs(context.Background(), &vars, false).HasError())
	require.Len(t, vars, 1)
	assert.True(t, vars[0].IsReadOnly.ValueBool(), "is_read_only is read back")
}

func TestVariableGroupDataSource_Read_byIDNotFound(t *testing.T) {
	d, taskMock, _ := newVariableGroupDataSource(t)
	taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})

	id := int64(404)
	resp, _ := readDataSource(t, d, variableGroupDataConfig(t, nil, &id))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not found")
}

func TestVariableGroupDataSource_Read_byNameIsExact(t *testing.T) {
	t.Run("a wildcard or prefix hit is not taken as the match", func(t *testing.T) {
		d, taskMock, buildMock := newVariableGroupDataSource(t)
		taskMock.EXPECT().GetVariableGroups(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.GetVariableGroupsArgs) (*[]taskagent.VariableGroup, error) {
				assert.Nil(t, args.Top, "the lookup must see every candidate, not only the first")
				return &[]taskagent.VariableGroup{apiVariableGroup(1, "app-old"), apiVariableGroup(2, "app")}, nil
			},
		)
		buildMock.EXPECT().GetProjectResources(gomock.Any(), gomock.Any()).Return(authorizedRefs("2", false), nil)

		name := "app"
		resp, model := readDataSource(t, d, variableGroupDataConfig(t, &name, nil))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "2", model.ID.ValueString())
	})

	t.Run("no exact match is an error", func(t *testing.T) {
		d, taskMock, _ := newVariableGroupDataSource(t)
		taskMock.EXPECT().GetVariableGroups(gomock.Any(), gomock.Any()).Return(&[]taskagent.VariableGroup{apiVariableGroup(1, "app-old")}, nil)

		name := "app"
		resp, _ := readDataSource(t, d, variableGroupDataConfig(t, &name, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "unable to find")
	})

	t.Run("two groups with the name is an error, not a silent first match", func(t *testing.T) {
		d, taskMock, _ := newVariableGroupDataSource(t)
		taskMock.EXPECT().GetVariableGroups(gomock.Any(), gomock.Any()).Return(&[]taskagent.VariableGroup{apiVariableGroup(1, "app"), apiVariableGroup(2, "APP")}, nil)

		name := "app"
		resp, _ := readDataSource(t, d, variableGroupDataConfig(t, &name, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "variable_group_id")
	})
}

func TestVariableGroupDataSource_flattenKeyVault(t *testing.T) {
	d := &VariableGroupDataSource{}
	id := 3
	vg := taskagent.VariableGroup{
		Id:   &id,
		Name: converter.String("kv"),
		Type: converter.String(azureKeyVaultType),
		ProviderData: map[string]interface{}{
			"vault":             "my-vault",
			"serviceEndpointId": testVGEndpointID,
			"lastRefreshedOn":   "2026-12-01T10:00:00Z",
		},
		Variables: &map[string]interface{}{"s": map[string]interface{}{"contentType": "text", "enabled": true}},
	}

	model, diags := d.flattenToDataModel(context.Background(), &vg, testVGProjectID)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, azureKeyVaultType, model.Type.ValueString())

	var kv []keyVaultDataModel
	require.False(t, model.KeyVault.ElementsAs(context.Background(), &kv, false).HasError())
	require.Len(t, kv, 1)
	assert.Equal(t, "my-vault", kv[0].Name.ValueString())
	assert.Equal(t, testVGEndpointID, kv[0].ServiceEndpointID.ValueString())
	assert.Equal(t, "2026-12-01T10:00:00Z", kv[0].LastRefreshedOn.ValueString())
	assert.False(t, model.KeyVault.IsNull())
}

// The service never returns the value of a secret variable, so the data source's secret_value is always
// empty; its description says so rather than promising a secret.
func TestVariableGroupDataSource_SecretValueDescriptionSaysItIsAlwaysEmpty(t *testing.T) {
	var resp datasource.SchemaResponse
	NewVariableGroupDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	variable, ok := resp.Schema.Attributes["variable"].(schema.ListNestedAttribute)
	require.True(t, ok)
	require.Contains(t, variable.NestedObject.Attributes["secret_value"].GetDescription(), "Always empty")
}
