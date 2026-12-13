package accounts

import (
	"fmt"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/orgurl"
)

// accountsOrganization is an Azure DevOps Services organisation as named by the
// organisation URL of the provider connection, with the VSSPS host that serves
// its identity APIs.
type accountsOrganization struct {
	// name is the organisation name, lower-cased.
	name string
	// vsspsURL is the base URL of the organisation's VSSPS host.
	vsspsURL string
}

// accountsOrganizationFromURL derives the organisation and its VSSPS host from
// the organisation URL of the connection. Both Azure DevOps Services shapes are
// recognised: https://dev.azure.com/<org> and https://<org>.visualstudio.com.
// Any other URL (an on-premises server) is an error: it has no VSSPS host.
func accountsOrganizationFromURL(orgURL string) (accountsOrganization, error) {
	org, err := orgurl.Parse(orgURL)
	if err != nil {
		return accountsOrganization{}, err
	}
	if org.Sub != "" {
		return accountsOrganization{}, fmt.Errorf("organization URL %q is not of the form %s", orgURL, org.URL())
	}
	vsspsURL, err := org.ServiceURL("vssps")
	if err != nil {
		return accountsOrganization{}, err
	}
	return accountsOrganization{name: strings.ToLower(org.Name), vsspsURL: strings.ToLower(vsspsURL)}, nil
}
