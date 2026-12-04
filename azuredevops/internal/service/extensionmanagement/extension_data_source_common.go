package extensionmanagement

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

// extensionDataSourceConfigure injects the aggregated client into a data source.
// It returns nil (and no diagnostic) before the provider is configured.
func extensionDataSourceConfigure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return nil
	}
	return agg
}

// extensionDataSourceAPI returns the extension data client for a data source's
// Read, adding the diagnostic itself when it is not available.
func extensionDataSourceAPI(agg *client.AggregatedClient, resp *datasource.ReadResponse) (extensionmgmtdata.Client, bool) {
	api, err := extensionDataClient(agg)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return nil, false
	}
	return api, true
}

// extensionIdentityParts reads the id and display name of an identity reference
// that the service may omit.
func extensionIdentityParts(id, displayName *string) (string, string) {
	var gotID, gotName string
	if id != nil {
		gotID = *id
	}
	if displayName != nil {
		gotName = *displayName
	}
	return gotID, gotName
}

// extensionStringValue dereferences an optional string.
func extensionStringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// extensionTimeString renders a service timestamp as RFC 3339, or "" when absent.
func extensionTimeString(t *azuredevops.Time) string {
	if t == nil {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}
