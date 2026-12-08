//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The service returns the function key of an Invoke Azure Function check in clear text, and a data source
// returns no secret value: the data source has no function_key attribute, and a check that holds a key is
// read without it.
func TestUnitAzureFunctionCheckData_ReturnsNoFunctionKey(t *testing.T) {
	var sch datasource.SchemaResponse
	NewAzureFunctionCheckDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	assert.NotContains(t, sch.Schema.Attributes, "function_key")

	in := azureFunctionTestModel()
	require.Equal(t, "k", in.FunctionKey.ValueString(), "the stored check holds a key")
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
}
