package build

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// build05Client extracts the aggregated client a data source of this package was configured with.
// It returns nil and no diagnostic when the provider has not been configured yet.
func build05Client(providerData any, dataSource string) (*client.AggregatedClient, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	c, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected Provider Data",
			fmt.Sprintf("%s: expected *client.AggregatedClient, got %T", dataSource, providerData))
		return nil, diags
	}
	return c, diags
}

// build05Time renders a service timestamp as RFC 3339, or null when the service sent none.
func build05Time(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// build05StringMap converts a service string map to a Terraform map, null when the service sent none.
func build05StringMap(m *map[string]string) (types.Map, diag.Diagnostics) {
	if m == nil {
		return types.MapNull(types.StringType), nil
	}
	values := make(map[string]attr.Value, len(*m))
	for k, v := range *m {
		values[k] = types.StringValue(v)
	}
	return types.MapValue(types.StringType, values)
}

// build05IdentityID and build05IdentityName read the id and display name of an identity reference.
func build05IdentityID(ref *webapi.IdentityRef) types.String {
	if ref == nil {
		return types.StringNull()
	}
	return types.StringPointerValue(ref.Id)
}

func build05IdentityName(ref *webapi.IdentityRef) types.String {
	if ref == nil {
		return types.StringNull()
	}
	return types.StringPointerValue(ref.DisplayName)
}

// build05Int64 converts an optional service int.
func build05Int64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
