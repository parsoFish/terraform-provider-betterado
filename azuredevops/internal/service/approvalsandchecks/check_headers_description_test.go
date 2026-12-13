//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/require"
)

// The service stores and returns the request headers of an Invoke Azure Function and an Invoke REST API
// check in clear text, so the attribute is shown in plans and state; the description says so and points at
// what the check offers for a credential.
func TestCheckHeadersDescriptionsSayTheyAreClearText(t *testing.T) {
	ctx := context.Background()
	for name, r := range map[string]resource.Resource{
		"betterado_check_azure_function": NewAzureFunctionCheckResource(),
		"betterado_check_rest_api":       NewRestAPIResource(),
	} {
		var resp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		desc := resp.Schema.Attributes["headers"].GetDescription()
		require.Contains(t, desc, "clear text", "resource %s", name)
		require.Contains(t, desc, "variable_group_name", "resource %s", name)
	}
	for name, d := range map[string]datasource.DataSource{
		"betterado_check_azure_function": NewAzureFunctionCheckDataSource(),
		"betterado_check_rest_api":       NewRestAPIDataSource(),
	} {
		var resp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &resp)
		require.Contains(t, resp.Schema.Attributes["headers"].GetDescription(), "clear text", "data source %s", name)
	}
	var fn resource.SchemaResponse
	NewAzureFunctionCheckResource().Schema(ctx, resource.SchemaRequest{}, &fn)
	require.Contains(t, fn.Schema.Attributes["headers"].GetDescription(), "function_key")
	var rest resource.SchemaResponse
	NewRestAPIResource().Schema(ctx, resource.SchemaRequest{}, &rest)
	require.Contains(t, rest.Schema.Attributes["headers"].GetDescription(), "connected_service_name")
}
