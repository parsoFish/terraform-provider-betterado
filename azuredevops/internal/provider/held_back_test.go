//go:build all || provider_framework

package provider

import (
	"context"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/require"
)

const (
	servedResourceCount   = 300
	servedDataSourceCount = 522
)

// heldBackResourceNames and heldBackDataSourceNames are the twelve types that
// have never run against a real organisation and are not served in 3.0.0.
var heldBackResourceNames = []string{
	"betterado_organization_policy",
	"betterado_tenant_policy",
	"betterado_oauth_host_authorization",
	"betterado_oauth_app_registration",
	"betterado_audit_stream",
	"betterado_licensing_extension_assignment",
	"betterado_token_revocation_rule",
	"betterado_oauth_whitelist_entry",
	"betterado_collection",
}

var heldBackDataSourceNames = []string{
	"betterado_entra_app_info",
	"betterado_tenant_policy_information",
	"betterado_commerce_offer_subscription",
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

func heldBackTestDataSourceNames(t *testing.T, factories []func() datasource.DataSource) []string {
	t.Helper()
	names := make([]string, 0, len(factories))
	for _, factory := range factories {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: providerTypeName}, &resp)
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
	servedData := heldBackTestDataSourceNames(t, p.DataSources(context.Background()))
	for _, name := range heldBackDataSourceNames {
		require.NotContains(t, servedData, name, "%s is held back and must not be served", name)
	}
}

func TestHeldBack_ListsStillBuildTheTwelveTypes(t *testing.T) {
	gotResources := heldBackTestResourceNames(t, heldBackResources())
	sort.Strings(gotResources)
	wantResources := append([]string(nil), heldBackResourceNames...)
	sort.Strings(wantResources)
	require.Equal(t, wantResources, gotResources, "heldBackResources() must build exactly the nine held-back resources")

	gotData := heldBackTestDataSourceNames(t, heldBackDataSources())
	sort.Strings(gotData)
	wantData := append([]string(nil), heldBackDataSourceNames...)
	sort.Strings(wantData)
	require.Equal(t, wantData, gotData, "heldBackDataSources() must build exactly the three held-back data sources")
}

func TestHeldBack_ServedCounts(t *testing.T) {
	p := &BetteradoFrameworkProvider{}
	require.Len(t, p.Resources(context.Background()), servedResourceCount)
	require.Len(t, p.DataSources(context.Background()), servedDataSourceCount)
}
