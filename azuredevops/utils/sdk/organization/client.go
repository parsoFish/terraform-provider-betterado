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

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/orgurl"
)

// This API is not publicly released, and the client is generated based on the
// API: https://vssps.dev.azure.com/{org}/_apis/Organization/Collections/Me
//
// The service answers it on the modern vssps host with the api-version below
// (7.1 without the preview suffix is refused with a 400).

const (
	collectionsMePath = "_apis/Organization/Collections/Me"
	apiVersion        = "7.1-preview"

	organizationModernHost      = "dev.azure.com"
	organizationModernVsspsHost = "vssps.dev.azure.com"
)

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

	// GetCurrentOrganization reads Organizations/me: the account the signed-in
	// user belongs to, with the collections (the organisations) it holds.
	GetCurrentOrganization(ctx context.Context) (*Account, error)

	// UpdateCollectionProperties adds, replaces and removes properties of a
	// collection (PATCH Collections/{id}/Properties; GET answers 405). The
	// properties are read from the "properties" field of the collection.
	UpdateCollectionProperties(ctx context.Context, args UpdateCollectionPropertiesArgs) error
	// UpdateOrganizationProperties does the same for the account (PATCH Organizations/{id}/Properties).
	UpdateOrganizationProperties(ctx context.Context, args UpdateOrganizationPropertiesArgs) error

	// GetCollectionAvatar reads the avatar of a collection (GET Collections/{id}/Avatar
	// answers the PNG image; the id must be the collection's real id, "me" is refused with 400).
	GetCollectionAvatar(ctx context.Context, args GetCollectionAvatarArgs) ([]byte, error)
	// SetCollectionAvatar replaces the avatar with an image (PUT Collections/{id}/Avatar).
	SetCollectionAvatar(ctx context.Context, args SetCollectionAvatarArgs) error
	// DeleteCollectionAvatar removes the avatar (DELETE Collections/{id}/Avatar).
	DeleteCollectionAvatar(ctx context.Context, args DeleteCollectionAvatarArgs) error

	// GetOrganizationLogo reads the logo of the account (GET Organizations/{id}/Logo).
	// The route answered 404 ("controller not found") to every GET read live, with the
	// account id and with "me", so the read path is unconfirmed.
	GetOrganizationLogo(ctx context.Context, args GetOrganizationLogoArgs) ([]byte, error)
	// SetOrganizationLogo replaces the logo with an image (PUT Organizations/{id}/Logo).
	SetOrganizationLogo(ctx context.Context, args SetOrganizationLogoArgs) error
	// DeleteOrganizationLogo removes the logo (DELETE Organizations/{id}/Logo).
	DeleteOrganizationLogo(ctx context.Context, args DeleteOrganizationLogoArgs) error
}

type ClientImpl struct {
	Client azuredevops.Client
	// BaseURL is the scheme and host the organization routes are served from.
	BaseURL string
	// baseURLErr is the reason BaseURL could not be derived from the connection.
	baseURLErr error
	// APIBaseURL replaces the organization-scoped VSSPS root (tests only).
	APIBaseURL string
	// OrgHostRoot is the root of the Organization area on the organization's own VSSPS host
	// (https://<organization>.vssps.visualstudio.com/_apis/Organization), set for an
	// organization URL in the legacy form. That host is the organization, so its routes carry
	// no organization segment. Empty for https://dev.azure.com/<organization>, whose
	// organization-scoped root is organizationAPIBaseURL.
	OrgHostRoot string
	// Vssps is bound to the vssps host of the organisation and VsspsUrl is its base URL.
	Vssps    azuredevops.Client
	VsspsUrl string
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	baseURL, err := organizationVsspsBaseURL(connection.BaseUrl)
	vssps, vsspsUrl := connection.GetVsspsClient()
	return &ClientImpl{
		Client:      *client,
		BaseURL:     baseURL,
		baseURLErr:  err,
		OrgHostRoot: organizationHostRoot(connection.BaseUrl),
		Vssps:       *vssps,
		VsspsUrl:    vsspsUrl,
	}
}

// organizationVsspsBaseURL maps a connection base URL to the host that serves
// the organization routes: https://dev.azure.com/{org} is served by
// https://vssps.dev.azure.com; any other host (a proxy, a test server) is used as given.
func organizationVsspsBaseURL(connectionBaseURL string) (string, error) {
	u, err := url.Parse(connectionBaseURL)
	if err != nil {
		return "", fmt.Errorf("parsing the connection base URL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("the connection base URL %q has no scheme or host", connectionBaseURL)
	}
	host := u.Host
	if strings.EqualFold(host, organizationModernHost) {
		host = organizationModernVsspsHost
	}
	return u.Scheme + "://" + host, nil
}

// organizationHostRoot is the root of the Organization area on the organization's own VSSPS host
// for a legacy organization URL (https://<organization>.visualstudio.com), and empty for any
// other URL: https://dev.azure.com/<organization> is served by the organization-scoped root of
// organizationAPIBaseURL.
func organizationHostRoot(connectionBaseURL string) string {
	org, err := orgurl.Parse(connectionBaseURL)
	if err != nil || org.Form != orgurl.Legacy {
		return ""
	}
	vssps, err := org.ServiceURL("vssps")
	if err != nil {
		return ""
	}
	return vssps + "/_apis/Organization"
}

func (c ClientImpl) GetOrganization(ctx context.Context, organizationName string) (*Organization, error) {
	if c.baseURLErr != nil {
		return nil, c.baseURLErr
	}
	if strings.TrimSpace(organizationName) == "" {
		return nil, fmt.Errorf("organization name must not be empty")
	}
	fullURL := fmt.Sprintf("%s/%s/%s", c.BaseURL, url.PathEscape(organizationName), collectionsMePath)
	if c.OrgHostRoot != "" {
		fullURL = c.OrgHostRoot + "/Collections/Me"
	}
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, fullURL, apiVersion, nil, "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}

	var responseValue Organization
	if err := c.Client.UnmarshalBody(resp, &responseValue); err != nil {
		return nil, fmt.Errorf("decoding the organization collection: %w", err)
	}
	return &responseValue, nil
}

func (c ClientImpl) organizationAPIRoot(organizationName string) string {
	if c.APIBaseURL != "" {
		return strings.TrimRight(c.APIBaseURL, "/")
	}
	if c.OrgHostRoot != "" {
		return c.OrgHostRoot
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
