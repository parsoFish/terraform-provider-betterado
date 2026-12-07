package work

import (
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// The list data sources of the work package (betterado_boards, betterado_board_charts,
// betterado_team_iterations and betterado_board_row_suggested_values) share these helpers.

// boardListsUUIDPattern matches the canonical form of a UUID.
var boardListsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// boardListsSegmentPattern matches a value that can stand as one segment of a route: not empty and
// without a slash.
var boardListsSegmentPattern = regexp.MustCompile(`^[^/]+$`)

// boardListsResolveClient returns the client the provider handed to a data source, or an error
// when the provider data is of another type. A nil provider data (the provider is not configured
// yet) returns no client and no error.
func boardListsResolveClient(providerData any) (*client.AggregatedClient, error) {
	if providerData == nil {
		return nil, nil
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		return nil, fmt.Errorf("expected *client.AggregatedClient, got: %T", providerData)
	}
	return agg, nil
}

// boardListsConfigure is the Configure method of the list data sources: it stores the client in
// target, and reports a provider data of the wrong type as a diagnostic.
func boardListsConfigure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse, target **client.AggregatedClient) {
	agg, err := boardListsResolveClient(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected Provider Data", err.Error())
		return
	}
	if agg != nil {
		*target = agg
	}
}

// boardListsStringOrNull returns the string a pointer holds, or null when it holds none.
func boardListsStringOrNull(value *string) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(*value)
}
