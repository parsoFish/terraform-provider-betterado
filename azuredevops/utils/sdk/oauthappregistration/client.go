// Package oauthappregistration is a small client for the OAuth application
// registration routes (_apis/DelegatedAuth/Registration) on the organisation's
// VSSPS host. The vendored SDK carries the models (delegatedauthorization) but
// no client methods. Requests go to an explicit URL so no resource-area
// discovery (an OPTIONS probe that can answer 401 on VSSPS for a PAT scoped to
// one organisation) is issued.
package oauthappregistration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
)

const (
	// apiVersion is the released version of the Registration route.
	apiVersion = "7.1"
	// registrationPath is the route, relative to the VSSPS host.
	registrationPath = "/_apis/DelegatedAuth/Registration"

	azureDevOpsHost    = "https://dev.azure.com/"
	azureDevOpsVsspsAt = "https://vssps.dev.azure.com/"
	legacyHostSuffix   = ".visualstudio.com"
	legacyVsspsSuffix  = ".vssps.visualstudio.com"
	httpsScheme        = "https://"
)

// Client reads OAuth application registrations. It never writes: the service
// answered the one create the provider tried with "Registration details is required."
type Client interface {
	GetRegistration(ctx context.Context, args GetRegistrationArgs) (*delegatedauthorization.Registration, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client  azuredevops.Client
	BaseURL string
}

// BaseURLForOrganization returns the VSSPS base URL of the organisation an
// organisation service URL names. A URL that is not an Azure DevOps Services
// address is returned unchanged.
func BaseURLForOrganization(organizationURL string) string {
	s := strings.ToLower(strings.TrimRight(organizationURL, "/"))
	if rest, ok := strings.CutPrefix(s, azureDevOpsHost); ok {
		org, _, _ := strings.Cut(rest, "/")
		return azureDevOpsVsspsAt + org
	}
	if strings.HasPrefix(s, httpsScheme) {
		host, _, _ := strings.Cut(strings.TrimPrefix(s, httpsScheme), "/")
		if org, ok := strings.CutSuffix(host, legacyHostSuffix); ok && !strings.Contains(org, ".") {
			return httpsScheme + org + legacyVsspsSuffix
		}
	}
	return s
}

// NewClient builds a Client on the organisation's VSSPS host, authenticating
// as the connection does.
func NewClient(connection *azuredevops.Connection) Client {
	return NewClientWithBaseURL(connection, BaseURLForOrganization(connection.BaseUrl))
}

// NewClientWithBaseURL builds a Client on an explicit base URL.
func NewClientWithBaseURL(connection *azuredevops.Connection, baseURL string) Client {
	vssps := &azuredevops.Connection{
		AuthProvider:            connection.AuthProvider,
		BaseUrl:                 baseURL,
		UserAgent:               connection.UserAgent,
		SuppressFedAuthRedirect: connection.SuppressFedAuthRedirect,
		ForceMsaPassThrough:     connection.ForceMsaPassThrough,
		Timeout:                 connection.Timeout,
		TlsConfig:               connection.TlsConfig,
	}
	return &ClientImpl{Client: *vssps.GetClientByUrl(baseURL), BaseURL: strings.TrimRight(baseURL, "/")}
}

// GetRegistrationArgs are the arguments of GetRegistration.
type GetRegistrationArgs struct {
	// (required) The registration (client) id.
	RegistrationId *uuid.UUID
}

// GetRegistration reads one registration. A missing registration is reported
// as an azuredevops.WrappedError with a 404 status.
func (c *ClientImpl) GetRegistration(ctx context.Context, args GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
	if args.RegistrationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.RegistrationId"}
	}
	return c.get(ctx, registrationPath+"/"+args.RegistrationId.String())
}

// get issues one GET and decodes the registration in the response, nil when
// the body is empty.
func (c *ClientImpl) get(ctx context.Context, path string) (*delegatedauthorization.Registration, error) {
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, c.BaseURL+path, apiVersion, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the response: %w", err)
	}
	raw = bytes.TrimPrefix(bytes.TrimSpace(raw), []byte("\xef\xbb\xbf"))
	if len(raw) == 0 {
		return nil, nil
	}
	var out delegatedauthorization.Registration
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decoding the registration: %w", err)
	}
	return &out, nil
}
