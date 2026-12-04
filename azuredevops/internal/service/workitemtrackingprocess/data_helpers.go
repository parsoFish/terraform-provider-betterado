package workitemtrackingprocess

// data_helpers.go — small helpers shared by the read-only data sources of this
// package.

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// configureDataSourceClient extracts the aggregated client from the provider
// data. It returns nil when the provider is not configured yet (the framework
// calls Configure before the provider has run during validation).
func configureDataSourceClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return nil
	}
	return c
}

// parseDataSourceUUID parses a UUID configuration value, returning a message
// naming the attribute when it is malformed.
func parseDataSourceUUID(attribute, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s %q is not a valid UUID: %w", attribute, value, err)
	}
	return id, nil
}

// optionalString maps an API string pointer to a framework value: null when
// the API did not return the property.
func optionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// lowerOptionalString is optionalString lower-cased: the service reports a
// picklist type as "String"/"Integer" where the list resource uses "string"/"integer".
func lowerOptionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(strings.ToLower(*s))
}

// optionalBool maps an API bool pointer to a framework value: null when the
// API did not return the property.
func optionalBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}
