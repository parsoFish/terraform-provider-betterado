//go:build all || provider_framework

package provider

import (
	"context"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/require"
)

const (
	servedResourceCount   = 299
	servedDataSourceCount = 522
)

// heldBackResourceNames is the one type that has never run against a real
// organisation and is not served in 3.0.0 until it has (the operator decides
// whether it may be created live).
var heldBackResourceNames = []string{
	"betterado_audit_stream",
}

func heldBackTestResourceNames(t *testing.T, factories []func() resource.Resource) []string {
	t.Helper()
	names := make([]string, 0, len(factories))
	for _, factory := range factories {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: providerTypeName}, &resp)
		names = append(names, resp.TypeName)
	}
	return names
}

func TestHeldBack_NotServed(t *testing.T) {
	p := &BetteradoFrameworkProvider{}
	served := heldBackTestResourceNames(t, p.Resources(context.Background()))
	for _, name := range heldBackResourceNames {
		require.NotContains(t, served, name, "%s is held back and must not be served", name)
	}
}

func TestHeldBack_ListStillBuildsTheThreeTypes(t *testing.T) {
	gotResources := heldBackTestResourceNames(t, heldBackResources())
	sort.Strings(gotResources)
	wantResources := append([]string(nil), heldBackResourceNames...)
	sort.Strings(wantResources)
	require.Equal(t, wantResources, gotResources, "heldBackResources() must build exactly the three held-back resources")
}

func TestHeldBack_ServedCounts(t *testing.T) {
	p := &BetteradoFrameworkProvider{}
	require.Len(t, p.Resources(context.Background()), servedResourceCount)
	require.Len(t, p.DataSources(context.Background()), servedDataSourceCount)
}
