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

// Client reads and writes OAuth application registrations.
type Client interface {
	CreateRegistration(ctx context.Context, args CreateRegistrationArgs) (*delegatedauthorization.Registration, error)
	UpdateRegistration(ctx context.Context, args UpdateRegistrationArgs) (*delegatedauthorization.Registration, error)
	GetRegistration(ctx context.Context, args GetRegistrationArgs) (*delegatedauthorization.Registration, error)
	DeleteRegistration(ctx context.Context, args DeleteRegistrationArgs) error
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

// CreateRegistrationArgs are the arguments of CreateRegistration.
type CreateRegistrationArgs struct {
	// (required) The registration to create.
	Registration *delegatedauthorization.Registration
}

// CreateRegistration registers an OAuth application. The response carries the
// client secret the service mints; callers must not keep it.
func (c *ClientImpl) CreateRegistration(ctx context.Context, args CreateRegistrationArgs) (*delegatedauthorization.Registration, error) {
	if args.Registration == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Registration"}
	}
	return c.send(ctx, http.MethodPost, registrationPath, args.Registration)
}

// UpdateRegistrationArgs are the arguments of UpdateRegistration.
type UpdateRegistrationArgs struct {
	// (required) The registration to write; its RegistrationId names the target.
	Registration *delegatedauthorization.Registration
}

// UpdateRegistration replaces the writable fields of a registration. The
// service may answer with the registration or with an empty body (nil).
func (c *ClientImpl) UpdateRegistration(ctx context.Context, args UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
	if args.Registration == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Registration"}
	}
	if args.Registration.RegistrationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Registration.RegistrationId"}
	}
	return c.send(ctx, http.MethodPut, registrationPath, args.Registration)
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
	return c.send(ctx, http.MethodGet, registrationPath+"/"+args.RegistrationId.String(), nil)
}

// DeleteRegistrationArgs are the arguments of DeleteRegistration.
type DeleteRegistrationArgs struct {
	// (required) The registration (client) id.
	RegistrationId *uuid.UUID
}

// DeleteRegistration deletes a registration.
func (c *ClientImpl) DeleteRegistration(ctx context.Context, args DeleteRegistrationArgs) error {
	if args.RegistrationId == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.RegistrationId"}
	}
	_, err := c.send(ctx, http.MethodDelete, registrationPath+"/"+args.RegistrationId.String(), nil)
	return err
}

// send issues one request and decodes the registration in the response, nil
// when the body is empty.
func (c *ClientImpl) send(ctx context.Context, method, path string, body *delegatedauthorization.Registration) (*delegatedauthorization.Registration, error) {
	var reader io.Reader
	mediaType := ""
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encoding the registration: %w", err)
		}
		reader = bytes.NewReader(payload)
		mediaType = "application/json"
	}
	req, err := c.Client.CreateRequestMessage(ctx, method, c.BaseURL+path, apiVersion, reader, mediaType, "application/json", nil)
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
