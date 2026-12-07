// Package licensing holds the data sources of the Azure DevOps licensing
// area: the licences held by group rules, the licence usage of the
// organisation and the extensions assigned in it.
package licensing

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// licensingDataSourceClient returns the aggregated client handed to Configure,
// or nil (with no diagnostic) when the provider has not been configured yet.
func licensingDataSourceClient(providerData any, diags *diag.Diagnostics) *client.AggregatedClient {
	if providerData == nil {
		return nil
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", providerData))
		return nil
	}
	return agg
}

// licensingTimeString renders a service timestamp as RFC 3339, or null.
func licensingTimeString(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// licensingStringOf renders any string-kinded enum pointer as a Terraform string.
func licensingStringOf[T ~string](v *T) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*v))
}

// licensingIntValue renders an optional count as a Terraform number.
func licensingIntValue(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// licensingSortedStrings returns a sorted copy of in.
func licensingSortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// licensingHashStrings is a stable id for a list of strings.
func licensingHashStrings(in []string) string {
	h := sha256.New()
	for _, s := range in {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
