//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The service returns the function key of an Invoke Azure Function check in clear text, and a data source
// returns no secret value: the data source has no function_key attribute, and a check that holds a key is
// read without it.
func TestUnitAzureFunctionCheckData_ReturnsNoFunctionKey(t *testing.T) {
	var sch datasource.SchemaResponse
	NewAzureFunctionCheckDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	assert.NotContains(t, sch.Schema.Attributes, "function_key")

	in := azureFunctionTestModel()
	in.FunctionKey = types.StringValue(taskCheckSecretMarker)
	require.Equal(t, taskCheckSecretMarker, in.FunctionKey.ValueString(), "the stored check holds a key")
	check, err := expandAzureFunctionCheck(&in)
	require.NoError(t, err)
	check.Id = ptrInt(41)
	d := &AzureFunctionCheckDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: &taskCheckFakeAPI{stored: check}}}

	resp, state := checkConfigTestRead(t, d, map[string]interface{}{"project_id": "proj", "id": "41"})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var functionURL, method string
	require.False(t, state.GetAttribute(context.Background(), path.Root("function_url"), &functionURL).HasError())
	require.False(t, state.GetAttribute(context.Background(), path.Root("method"), &method).HasError())
	assert.Equal(t, "https://contoso.example/api/gate", functionURL)
	assert.Equal(t, "PUT", method)
	assert.NotContains(t, taskCheckStateText(state), taskCheckSecretMarker, "the key is nowhere in the state")
}

// A check carries its secrets in its settings. None of the check configuration data sources puts them, or
// anything derived from them, into the state: the value is nowhere in it.
func checkConfigSecretCheck(id int) pipelineschecksextras.CheckConfiguration {
	check := checkConfigTestCheck(id, "Contoso gate", "environment", "7")
	check.Settings = map[string]interface{}{
		"displayName":   "Contoso gate",
		"definitionRef": map[string]interface{}{"id": azureFunctionCheckDefinition.ID},
		"inputs": map[string]interface{}{
			"function": "https://contoso.example/api/gate",
			"key":      taskCheckSecretMarker,
			"headers":  `{"X-Api-Key":"` + taskCheckSecretMarker + `"}`,
		},
	}
	return check
}

func TestUnitCheckConfigurationDataSources_PutNoSecretInTheState(t *testing.T) {
	t.Run("betterado_check_configuration", func(t *testing.T) {
		c, mock := checkConfigTestClient(t)
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
				check := checkConfigSecretCheck(41)
				return &check, nil
			},
		)
		resp, state := checkConfigTestRead(t, &CheckConfigurationDataSource{client: c}, map[string]interface{}{"project_id": checkConfigTestProject, "id": "41"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Contains(t, taskCheckStateText(state), "Contoso gate", "the check was read")
		assert.NotContains(t, taskCheckStateText(state), taskCheckSecretMarker)
	})
	t.Run("betterado_check_configurations", func(t *testing.T) {
		c, mock := checkConfigTestClient(t)
		mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
				list := []pipelineschecksextras.CheckConfiguration{checkConfigSecretCheck(4)}
				return &list, nil
			},
		)
		resp, state := checkConfigTestRead(t, &CheckConfigurationsDataSource{client: c}, map[string]interface{}{
			"project_id": checkConfigTestProject, "target_resource_id": "7", "target_resource_type": "environment",
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Contains(t, taskCheckStateText(state), "Contoso gate")
		assert.NotContains(t, taskCheckStateText(state), taskCheckSecretMarker)
	})
	t.Run("betterado_check_configurations_query", func(t *testing.T) {
		c, mock := checkConfigTestClient(t)
		mock.EXPECT().QueryCheckConfigurationsOnResources(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, pipelineschecksextras.QueryCheckConfigurationsOnResourcesArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
				list := []pipelineschecksextras.CheckConfiguration{checkConfigSecretCheck(9)}
				return &list, nil
			},
		)
		resp, state := checkConfigTestRead(t, &CheckConfigurationsQueryDataSource{client: c}, map[string]interface{}{
			"project_id": checkConfigTestProject,
			"resources":  checkConfigTestQueryResources([2]string{"7", "environment"}),
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Contains(t, taskCheckStateText(state), "Contoso gate")
		assert.NotContains(t, taskCheckStateText(state), taskCheckSecretMarker)
	})
}
