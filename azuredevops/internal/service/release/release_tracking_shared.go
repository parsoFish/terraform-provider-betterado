package release

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// releaseTrackingConfigure reads the provider's client for a data source of the release tracking family.
// It returns nil, with no diagnostic, while the provider is not yet configured.
func releaseTrackingConfigure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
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

// releaseTrackingNotConfigured is the diagnostic of a Read that runs before the client is configured.
func releaseTrackingNotConfigured(diags *diag.Diagnostics, typeName string) {
	diags.AddError("Client not configured", fmt.Sprintf("%s data source Read: provider client not configured", typeName))
}

// releaseTrackingStringList converts a slice of strings to a Terraform list; a nil slice is an empty list.
func releaseTrackingStringList(ctx context.Context, values []string) (types.List, diag.Diagnostics) {
	if values == nil {
		values = []string{}
	}
	return types.ListValueFrom(ctx, types.StringType, values)
}

// releaseTrackingString is null for an absent string.
func releaseTrackingString(value *string) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(*value)
}

// releaseTrackingEnum is null for an absent enum value.
func releaseTrackingEnum[E ~string](value *E) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*value))
}

// releaseTrackingInt is null for an absent integer.
func releaseTrackingInt(value *int) types.Int64 {
	if value == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*value))
}

// releaseTrackingTime formats a service timestamp as RFC 3339 (UTC); an absent one is null.
func releaseTrackingTime(value *azuredevops.Time) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(value.Time.UTC().Format(time.RFC3339))
}

// releaseTrackingIdentity is the display name of an identity; an absent one is null.
func releaseTrackingIdentity(value *webapi.IdentityRef) types.String {
	if value == nil {
		return types.StringNull()
	}
	return releaseTrackingString(value.DisplayName)
}

// joinReleaseTrackingValues lists the accepted values of a filter for its description.
func joinReleaseTrackingValues(values []string) string {
	return strings.Join(values, ", ")
}
