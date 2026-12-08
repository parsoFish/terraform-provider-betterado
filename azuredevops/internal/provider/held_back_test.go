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
	servedResourceCount   = 300
	servedDataSourceCount = 522
)

// heldBackResourceNames are the five types that have never run against a real
// organisation and are not served in 3.0.0 until they have.
var heldBackResourceNames = []string{
	"betterado_organization_policy",
	"betterado_oauth_host_authorization",
	"betterado_oauth_app_registration",
	"betterado_audit_stream",
	"betterado_oauth_whitelist_entry",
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

func TestHeldBack_ListStillBuildsTheFiveTypes(t *testing.T) {
	gotResources := heldBackTestResourceNames(t, heldBackResources())
	sort.Strings(gotResources)
	wantResources := append([]string(nil), heldBackResourceNames...)
	sort.Strings(wantResources)
	require.Equal(t, wantResources, gotResources, "heldBackResources() must build exactly the five held-back resources")
}

func TestHeldBack_ServedCounts(t *testing.T) {
	p := &BetteradoFrameworkProvider{}
	require.Len(t, p.Resources(context.Background()), servedResourceCount)
	require.Len(t, p.DataSources(context.Background()), servedDataSourceCount)
}
