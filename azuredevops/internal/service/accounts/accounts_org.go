package accounts

import (
	"fmt"
	"net/url"
	"strings"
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

const (
	accountsModernHost        = "dev.azure.com"
	accountsModernVSSPSHost   = "vssps.dev.azure.com"
	accountsLegacyHostSuffix  = ".visualstudio.com"
	accountsLegacyVSSPSSuffix = ".vssps.visualstudio.com"
)

// accountsOrganizationFromURL derives the organisation and its VSSPS host from
// the organisation URL of the connection. Both Azure DevOps Services shapes are
// recognised: https://dev.azure.com/<org> and https://<org>.visualstudio.com.
// Any other URL (an on-premises server) is an error: it has no VSSPS host.
func accountsOrganizationFromURL(orgURL string) (accountsOrganization, error) {
	parsed, err := url.Parse(strings.TrimSpace(orgURL))
	if err != nil {
		return accountsOrganization{}, fmt.Errorf("parsing organization URL: %w", err)
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case host == accountsModernHost:
		name := strings.ToLower(strings.Split(strings.Trim(parsed.Path, "/"), "/")[0])
		if name == "" {
			return accountsOrganization{}, fmt.Errorf("organization URL %q names no organization (expected https://%s/<organization>)", orgURL, accountsModernHost)
		}
		return accountsOrganization{name: name, vsspsURL: "https://" + accountsModernVSSPSHost + "/" + name}, nil
	case strings.HasSuffix(host, accountsLegacyHostSuffix):
		name := strings.TrimSuffix(host, accountsLegacyHostSuffix)
		if name == "" || strings.Contains(name, ".") {
			return accountsOrganization{}, fmt.Errorf("organization URL %q is not of the form https://<organization>%s", orgURL, accountsLegacyHostSuffix)
		}
		return accountsOrganization{name: name, vsspsURL: "https://" + name + accountsLegacyVSSPSSuffix}, nil
	default:
		return accountsOrganization{}, fmt.Errorf("organization URL %q is not an Azure DevOps Services URL, so it has no VSSPS host", orgURL)
	}
}
