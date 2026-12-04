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

// Scope names the record a property bag belongs to.
type Scope string

const (
	// ScopeOrganization is the parent organization record (Organizations/Me), the
	// one the signed-in account belongs to.
	ScopeOrganization Scope = "organization"
	// ScopeCollection is the Azure DevOps organization itself (Collections/Me).
	ScopeCollection Scope = "collection"
)

// resource returns the route segment of the scope.
func (s Scope) resource() (string, error) {
	switch s {
	case ScopeOrganization:
		return "Organizations", nil
	case ScopeCollection:
		return "Collections", nil
	}
	return "", fmt.Errorf("unknown organization property scope %q", string(s))
}

type Client interface {
	GetOrganization(ctx context.Context, organizationName string) (*Organization, error)
	// GetRecord reads the record of the scope that the credentials belong to
	// (Organizations/Me or Collections/Me) with the named properties. The record
	// lists only the properties asked for: the property routes are PATCH-only, and
	// this is the one place a property can be read back. With no names the record
	// carries no properties.
	GetRecord(ctx context.Context, organizationName string, scope Scope, propertyNames []string) (*Record, error)
	// UpdateProperties PATCHes the property bag of the record id with a JSON Patch
	// document.
	UpdateProperties(ctx context.Context, organizationName string, scope Scope, id string, operations []PropertyPatchOperation) error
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

func (c ClientImpl) GetRecord(ctx context.Context, organizationName string, scope Scope, propertyNames []string) (*Record, error) {
	resource, err := scope.resource()
	if err != nil {
		return nil, err
	}
	fullURL := fmt.Sprintf("%s/%s/Me", c.organizationAPIRoot(organizationName), resource)
	if len(propertyNames) > 0 {
		escaped := make([]string, 0, len(propertyNames))
		for _, name := range propertyNames {
			escaped = append(escaped, url.QueryEscape(name))
		}
		fullURL += "?propertyNames=" + strings.Join(escaped, ",")
	}
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, fullURL, organizationAPIVersion, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	var responseValue Record
	if err := c.Client.UnmarshalBody(resp, &responseValue); err != nil {
		return nil, err
	}
	return &responseValue, nil
}

func (c ClientImpl) UpdateProperties(ctx context.Context, organizationName string, scope Scope, id string, operations []PropertyPatchOperation) error {
	resource, err := scope.resource()
	if err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "id"}
	}
	if len(operations) == 0 {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "operations"}
	}
	body, err := json.Marshal(operations)
	if err != nil {
		return fmt.Errorf("encoding property patch: %w", err)
	}
	fullURL := fmt.Sprintf("%s/%s/%s/Properties", c.organizationAPIRoot(organizationName), resource, url.PathEscape(id))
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
