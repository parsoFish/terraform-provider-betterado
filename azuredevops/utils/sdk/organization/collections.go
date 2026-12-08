package organization

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// organizationRoutesAPIVersion is the version the Organization routes are served under (preview only:
	// a plain 7.1 is refused as a preview route).
	organizationRoutesAPIVersion = "7.1-preview.1"

	collectionsPath   = "/_apis/Organization/Collections"
	organizationsPath = "/_apis/Organization/Organizations"
)

func (c ClientImpl) GetCurrentOrganization(ctx context.Context) (*Account, error) {
	raw, err := c.Vssps.SendJson(ctx, http.MethodGet, c.VsspsUrl+organizationsPath+"/me", organizationRoutesAPIVersion, nil)
	if err != nil {
		return nil, err
	}
	var account Account
	if err := json.Unmarshal(raw, &account); err != nil {
		return nil, fmt.Errorf("decoding the account: %w", err)
	}
	return &account, nil
}

func (c ClientImpl) collectionUrl(id, suffix string) string {
	return c.VsspsUrl + collectionsPath + "/" + url.PathEscape(id) + suffix
}

func (c ClientImpl) organizationUrl(id, suffix string) string {
	return c.VsspsUrl + organizationsPath + "/" + url.PathEscape(id) + suffix
}

func jsonEncode(value interface{}) ([]byte, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encoding the request body: %w", err)
	}
	return payload, nil
}

func requireId(name string, id *string) error {
	if id == nil || strings.TrimSpace(*id) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: name}
	}
	return nil
}
