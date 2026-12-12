//go:build all || data_licensing_account_entitlement || data_licensing_account_entitlements || data_commerce_package || data_commerce_offer_meters || data_group_entitlement_members

package acceptancetests

import (
	"context"
	"os"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// memberEntitlement05Client builds an AggregatedClient from the AZDO env vars, for
// the read-back checks of the licensing, commerce and group entitlement member
// data sources.
func memberEntitlement05Client() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}
