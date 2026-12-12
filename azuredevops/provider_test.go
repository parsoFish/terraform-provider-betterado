package azuredevops_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops"
	"github.com/stretchr/testify/require"
)

// Resources and data sources are registered, and asserted, in
// internal/provider; this file holds the provider's own configuration schema.
func TestProvider_SchemaIsValid(t *testing.T) {
	type testParams struct {
		name      string
		required  bool
		sensitive bool
	}

	tests := []testParams{
		{"org_service_url", false, false},
		{"personal_access_token", false, true},

		{"client_id", false, false},
		{"client_id_file_path", false, false},
		{"tenant_id", false, false},
		{"auxiliary_tenant_ids", false, false},
		{"client_certificate_path", false, false},
		{"client_certificate", false, true},
		{"client_certificate_password", false, true},
		{"client_secret", false, true},
		{"client_secret_path", false, false},
		{"oidc_request_token", false, true},
		{"oidc_request_url", false, false},
		{"oidc_token", false, true},
		{"oidc_token_file_path", false, false},
		{"oidc_azure_service_connection_id", false, false},
		{"use_oidc", false, false},
		{"use_msi", false, false},
		{"use_cli", false, false},
	}

	var resp provider.SchemaResponse
	azuredevops.NewFrameworkProvider("test").Schema(context.Background(), provider.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	attributes := resp.Schema.Attributes
	require.Equal(t, len(tests), len(attributes), "There are an unexpected number of properties in the schema")

	for _, test := range tests {
		require.Contains(t, attributes, test.name, "An expected property was not found in the schema")
		require.NotNil(t, attributes[test.name], "A property in the schema cannot have a nil value")
		require.Equal(t, test.sensitive, attributes[test.name].IsSensitive(), "%s has an incorrect sensitivity value", test.name)
		require.Equal(t, test.required, attributes[test.name].IsRequired(), "%s has an incorrect required value", test.name)
	}
}
