//go:build all || resource_identity_scope || data_identity_scope

package acceptancetests

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func identityScopeDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// identityScopeRESTURL is the GET url of a scope on the identity (vssps) host.
func identityScopeRESTURL(scopeID string) string {
	org := ""
	if u, err := url.Parse(os.Getenv("AZDO_ORG_SERVICE_URL")); err == nil {
		org = strings.Trim(u.Path, "/")
	}
	return fmt.Sprintf("https://vssps.dev.azure.com/%s/_apis/Scopes/%s?api-version=7.1-preview.2", org, scopeID)
}
