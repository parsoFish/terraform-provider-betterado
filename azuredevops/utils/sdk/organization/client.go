package organization

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// This API is not publicly released, and the client is generated based on the
// API:https://<orgName>.vssps.visualstudio.com/_apis/Organization/Collections/me

const baseUrl = "https://%s.vssps.visualstudio.com/_apis/Organization/Collections/me"

// organizationAPIVersion is the preview version the Organization area is served at.
const organizationAPIVersion = "7.1-preview.1"

// organizationAPIBaseURL is the organization-scoped VSSPS root of the Organization area.
const organizationAPIBaseURL = "https://vssps.dev.azure.com/%s/_apis/Organization"

type Client interface {
	GetOrganization(ctx context.Context, organizationName string) (*Organization, error)
	// GetParentOrganization reads the parent organization record of the organization
	// the credentials belong to (Organizations/Me). It is the only place the
	// organization property bag can be read back: the Properties route is PATCH-only.
	GetParentOrganization(ctx context.Context, organizationName string) (*ParentOrganization, error)
	// UpdateOrganizationProperties PATCHes the organization property bag with a JSON
	// Patch document.
	UpdateOrganizationProperties(ctx context.Context, organizationName, organizationID string, operations []PropertyPatchOperation) error
}

type ClientImpl struct {
	Client azuredevops.Client
	// APIBaseURL replaces the organization-scoped VSSPS root (tests only).
	APIBaseURL string
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{
		Client: *client,
	}
}

func (c ClientImpl) GetOrganization(ctx context.Context, organizationName string) (*Organization, error) {
	fullUrl := fmt.Sprintf(baseUrl, organizationName)
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, fullUrl, "", nil, "application/json", "", nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}

	var responseValue Organization
	err = c.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

func (c ClientImpl) organizationAPIRoot(organizationName string) string {
	if c.APIBaseURL != "" {
		return strings.TrimRight(c.APIBaseURL, "/")
	}
	return fmt.Sprintf(organizationAPIBaseURL, url.PathEscape(organizationName))
}

func (c ClientImpl) GetParentOrganization(ctx context.Context, organizationName string) (*ParentOrganization, error) {
	fullURL := c.organizationAPIRoot(organizationName) + "/Organizations/Me"
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, fullURL, organizationAPIVersion, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	var responseValue ParentOrganization
	if err := c.Client.UnmarshalBody(resp, &responseValue); err != nil {
		return nil, err
	}
	return &responseValue, nil
}

func (c ClientImpl) UpdateOrganizationProperties(ctx context.Context, organizationName, organizationID string, operations []PropertyPatchOperation) error {
	if strings.TrimSpace(organizationID) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "organizationID"}
	}
	if len(operations) == 0 {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "operations"}
	}
	body, err := json.Marshal(operations)
	if err != nil {
		return fmt.Errorf("encoding organization property patch: %w", err)
	}
	fullURL := fmt.Sprintf("%s/Organizations/%s/Properties", c.organizationAPIRoot(organizationName), url.PathEscape(organizationID))
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodPatch, fullURL, organizationAPIVersion, bytes.NewReader(body), "application/json-patch+json", "application/json", nil)
	if err != nil {
		return err
	}
	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return err
	}
	if resp != nil && resp.Body != nil {
		return resp.Body.Close()
	}
	return nil
}
