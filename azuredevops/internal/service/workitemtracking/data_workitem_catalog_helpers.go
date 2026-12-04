package workitemtracking

// data_workitem_catalog_helpers.go — small helpers shared by the read-only
// work item catalogue data sources (icons, relation types, tags, recycle bin,
// templates, project work item types). Names carry the witCatalog prefix so
// they cannot collide with helpers other work packages add to this package.

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// witCatalogClient extracts the aggregated client from the provider data. It
// returns nil when the provider is not configured yet (the framework calls
// Configure before the provider has run during validation).
func witCatalogClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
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

// witCatalogString maps an API string pointer to a framework value: null when
// the API did not return the property.
func witCatalogString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// witCatalogBool maps an API bool pointer to a framework value: null when the
// API did not return the property.
func witCatalogBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}
