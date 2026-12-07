// Package tenantpolicyvalues is a small client for the tenant policies of
// Azure DevOps Services: the settings the Microsoft Entra tenant applies to
// every organisation it backs (Policy.AllowOrgAccessOutsideTenant, ...).
//
// The routes are served on the organisation's vssps host:
//
//   - TenantPolicy/Policies/{policyName} GET answers 200. The body is null for
//     a policy the tenant has set no value for (every policy of an organisation
//     that is not backed by an Entra tenant, whatever the name).
//   - TenantPolicy/Policies/{policyName} PATCH sets the value. It needs a
//     tenant administrator; the body below is the shape of the organisation
//     policy call and has not been confirmed against a live tenant.
//
// The requests go to an explicit URL instead of resolving the route through
// the location service: that lookup is an OPTIONS call to the vssps host which
// is answered 401 for a personal access token scoped to one organisation.
package tenantpolicyvalues

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// apiVersion is the preview version the routes are served under.
	apiVersion = "7.1-preview.1"

	policiesPath = "/_apis/TenantPolicy/Policies/"

	servicesHost      = "https://dev.azure.com/"
	servicesVsspsHost = "https://vssps.dev.azure.com/"
	legacyHostSuffix  = ".visualstudio.com"
	legacyVsspsSuffix = ".vssps.visualstudio.com"
	httpsScheme       = "https://"
	jsonMediaType     = "application/json"
	byteOrderMark     = "\xef\xbb\xbf"
)

// Policy is a tenant policy that has a value.
type Policy struct {
	Name  string
	Value bool
}

// Client reads and writes the tenant policies.
type Client interface {
	// GetPolicy reads a tenant policy. It answers nil, with no error, for a
	// policy the tenant has set no value for.
	GetPolicy(ctx context.Context, name string) (*Policy, error)
	// SetPolicy sets the tenant's value of a policy.
	SetPolicy(ctx context.Context, name string, value bool) error
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
	// BaseURL is the vssps base URL the requests go to, without a trailing slash.
	BaseURL string
}

// NewClient binds a client to the vssps host of the connection's organisation.
func NewClient(connection *azuredevops.Connection) Client {
	baseURL := vsspsBaseURL(connection.BaseUrl)
	return &ClientImpl{Client: *connection.GetClientByUrl(baseURL), BaseURL: baseURL}
}

// UnavailableClient answers every call with Err.
type UnavailableClient struct{ Err error }

func (u UnavailableClient) err() error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("tenant policies are not available")
}

// GetPolicy implements Client.
func (u UnavailableClient) GetPolicy(context.Context, string) (*Policy, error) { return nil, u.err() }

// SetPolicy implements Client.
func (u UnavailableClient) SetPolicy(context.Context, string, bool) error { return u.err() }

// vsspsBaseURL returns the vssps base URL of the organisation an organisation
// URL names (https://dev.azure.com/org gives https://vssps.dev.azure.com/org).
// A URL that is not an Azure DevOps Services address is returned unchanged,
// without a trailing slash.
func vsspsBaseURL(organizationURL string) string {
	trimmed := strings.TrimRight(organizationURL, "/")
	lowered := strings.ToLower(trimmed)
	if strings.HasPrefix(lowered, servicesHost) {
		organization, _, _ := strings.Cut(trimmed[len(servicesHost):], "/")
		return servicesVsspsHost + organization
	}
	if strings.HasPrefix(lowered, httpsScheme) {
		host, _, _ := strings.Cut(trimmed[len(httpsScheme):], "/")
		if organization, found := strings.CutSuffix(strings.ToLower(host), legacyHostSuffix); found && !strings.Contains(organization, ".") {
			return httpsScheme + organization + legacyVsspsSuffix
		}
	}
	return trimmed
}

func (c *ClientImpl) policyURL(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "name"}
	}
	return c.BaseURL + policiesPath + url.PathEscape(name), nil
}

// send sends one request and returns the response body without a byte order mark.
func (c *ClientImpl) send(ctx context.Context, method, fullURL string, body io.Reader, mediaType string) ([]byte, error) {
	request, err := c.Client.CreateRequestMessage(ctx, method, fullURL, apiVersion, body, mediaType, jsonMediaType, nil)
	if err != nil {
		return nil, err
	}
	response, err := c.Client.SendRequest(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close() //nolint:errcheck
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the response of %s %s: %w", method, request.URL.Path, err)
	}
	return bytes.TrimSpace(bytes.TrimPrefix(raw, []byte(byteOrderMark))), nil
}

// wirePolicy is the body of a tenant policy. The service sends the value as a
// boolean or as text ("True", "false"), and may wrap the policy in "policy".
type wirePolicy struct {
	Name             string          `json:"name"`
	Value            json.RawMessage `json:"value"`
	IsValueUndefined bool            `json:"isValueUndefined"`
	Policy           *wirePolicy     `json:"policy"`
}

// GetPolicy implements Client.
func (c *ClientImpl) GetPolicy(ctx context.Context, name string) (*Policy, error) {
	fullURL, err := c.policyURL(name)
	if err != nil {
		return nil, err
	}
	raw, err := c.send(ctx, http.MethodGet, fullURL, nil, "")
	if err != nil {
		return nil, fmt.Errorf("reading tenant policy %q: %w", name, err)
	}
	return decodePolicy(name, raw)
}

func decodePolicy(name string, raw []byte) (*Policy, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var wire wirePolicy
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decoding tenant policy %q: %w", name, err)
	}
	if wire.Policy != nil {
		wire = *wire.Policy
	}
	text := strings.Trim(strings.TrimSpace(string(wire.Value)), `"`)
	if wire.IsValueUndefined || text == "" || text == "null" {
		return nil, nil
	}
	value, err := strconv.ParseBool(strings.ToLower(text))
	if err != nil {
		return nil, fmt.Errorf("tenant policy %q has a value that is not a boolean: %s", name, string(wire.Value))
	}
	return &Policy{Name: name, Value: value}, nil
}

// SetPolicy implements Client.
func (c *ClientImpl) SetPolicy(ctx context.Context, name string, value bool) error {
	fullURL, err := c.policyURL(name)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{"policy": map[string]any{"name": name, "value": value}})
	if err != nil {
		return fmt.Errorf("encoding the request body: %w", err)
	}
	if _, err := c.send(ctx, http.MethodPatch, fullURL, bytes.NewReader(payload), jsonMediaType); err != nil {
		return fmt.Errorf("setting tenant policy %q: %w", name, err)
	}
	return nil
}
