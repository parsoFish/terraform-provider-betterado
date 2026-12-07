//go:build all || data_licensing_account_entitlement || data_licensing_account_entitlements || data_commerce_package || data_commerce_offer_meters || data_commerce_offer_subscription || data_group_entitlement_members

package acceptancetests

import (
	"fmt"
	"os"
	"strings"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// memberEntitlement05Client builds an AggregatedClient from the AZDO env vars, for
// the read-back checks of the licensing, commerce and group entitlement member
// data sources.
func memberEntitlement05Client() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// memberEntitlement05VsspsURL renders a GET url on the vssps host for evidence capture.
func memberEntitlement05VsspsURL(route string) string {
	parts := strings.Split(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "/")
	return fmt.Sprintf("https://vssps.dev.azure.com/%s/_apis/%s?api-version=7.1-preview.1", parts[len(parts)-1], route)
}

// memberEntitlement05VsaexURL renders a GET url on the vsaex host for evidence capture.
func memberEntitlement05VsaexURL(route string) string {
	parts := strings.Split(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "/")
	return fmt.Sprintf("https://vsaex.dev.azure.com/%s/_apis/%s?api-version=7.1-preview.1", parts[len(parts)-1], route)
}
