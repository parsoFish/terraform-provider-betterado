package release

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// releaseReadsConfigureClient is the Configure body shared by the read-only release
// data sources: it type-checks the provider data and returns the aggregated client.
func releaseReadsConfigureClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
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

// releaseReadsStringValue is a known string state value.
func releaseReadsStringValue(v string) types.String { return types.StringValue(v) }

// releaseReadsStringPtr converts an optional SDK string to a state value (null when absent).
func releaseReadsStringPtr(v *string) types.String { return types.StringPointerValue(v) }

// releaseReadsBoolPtr converts an optional SDK bool to a state value (null when absent).
func releaseReadsBoolPtr(v *bool) types.Bool { return types.BoolPointerValue(v) }

// releaseReadsInt64 converts an optional SDK int to a state value (null when absent).
func releaseReadsInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// releaseReadsTime renders an optional SDK time as RFC3339 (null when absent).
func releaseReadsTime(v *azuredevops.Time) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(v.Time.UTC().Format(time.RFC3339))
}

// releaseReadsIdentity returns the id and display name of an identity reference.
func releaseReadsIdentity(v *webapi.IdentityRef) (id, name types.String) {
	if v == nil {
		return types.StringNull(), types.StringNull()
	}
	return releaseReadsStringPtr(v.Id), releaseReadsStringPtr(v.DisplayName)
}

// releaseReadsJoinQuoted renders values as "a", "b" for a schema description.
func releaseReadsJoinQuoted(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, strconv.Quote(v))
	}
	return strings.Join(quoted, ", ")
}
