// Package oauthhostauthorization is a small client for the host authorization
// routes (_apis/DelegatedAuth/HostAuthorization) on the organisation's vssps
// host, and for the organisation's host id. The vendored SDK carries the
// models (delegatedauthorization) but no client methods.
//
// One route serves several methods, chosen by the query parameters the request
// carries; this client only issues the read:
//
//	GET    ?hostId=<organisation id>   the host authorizations of the organisation
//
// Requests go to an explicit URL, so no resource-area discovery (an OPTIONS
// probe that can answer 401 on vssps for a PAT scoped to one organisation) is
// issued.
package oauthhostauthorization

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
)

const (
	// hostAuthorizationAPIVersion is the version of the HostAuthorization route
	// (a preview-only route: the service refuses a plain 7.1).
	hostAuthorizationAPIVersion = "7.1-preview.1"
	// connectionDataAPIVersion is the version of the connection data route.
	connectionDataAPIVersion = "7.1-preview.1"

	hostAuthorizationPath = "/_apis/DelegatedAuth/HostAuthorization"
	connectionDataPath    = "/_apis/connectionData"
	jsonMediaType         = "application/json"
	byteOrderMark         = "\xef\xbb\xbf"
)

// Client reads the host authorizations of the organisation. It never writes: a
// host authorization lets an app act for the organisation's people.
type Client interface {
	// HostID returns the id of the organisation, which the service names the host.
	HostID(ctx context.Context) (uuid.UUID, error)
	// ListHostAuthorizations returns every host authorization of a host.
	ListHostAuthorizations(ctx context.Context, hostID uuid.UUID) ([]delegatedauthorization.HostAuthorization, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	// Vssps is bound to the vssps host of the organisation.
	Vssps azuredevops.Client
	// Organization is bound to the organisation's own host.
	Organization azuredevops.Client
	// VsspsURL and OrganizationURL are the base URLs the two clients address.
	VsspsURL        string
	OrganizationURL string
}

// NewClient builds a Client from a connection bound to the vssps host of the
// organisation and one bound to the organisation itself.
func NewClient(vssps, organization *azuredevops.Connection) Client {
	return &ClientImpl{
		Vssps:           *vssps.GetClientByUrl(vssps.BaseUrl),
		Organization:    *organization.GetClientByUrl(organization.BaseUrl),
		VsspsURL:        strings.TrimRight(vssps.BaseUrl, "/"),
		OrganizationURL: strings.TrimRight(organization.BaseUrl, "/"),
	}
}

// UnavailableClient answers every call with Err. It stands in where the
// organisation has no vssps host (Azure DevOps Server).
type UnavailableClient struct{ Err error }

func (u UnavailableClient) err() error {
	if u.Err != nil {
		return u.Err
	}
	return errors.New("OAuth host authorizations are not available")
}

// HostID implements Client.
func (u UnavailableClient) HostID(context.Context) (uuid.UUID, error) { return uuid.Nil, u.err() }

// ListHostAuthorizations implements Client.
func (u UnavailableClient) ListHostAuthorizations(context.Context, uuid.UUID) ([]delegatedauthorization.HostAuthorization, error) {
	return nil, u.err()
}

// HostID implements Client.
func (c *ClientImpl) HostID(ctx context.Context) (uuid.UUID, error) {
	raw, err := send(ctx, c.Organization, http.MethodGet, c.OrganizationURL+connectionDataPath, connectionDataAPIVersion)
	if err != nil {
		return uuid.Nil, fmt.Errorf("reading the organization's host id: %w", err)
	}
	var data struct {
		InstanceID *uuid.UUID `json:"instanceId"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return uuid.Nil, fmt.Errorf("decoding the connection data: %w", err)
	}
	if data.InstanceID == nil || *data.InstanceID == uuid.Nil {
		return uuid.Nil, errors.New("the connection data carries no instance id")
	}
	return *data.InstanceID, nil
}

// ListHostAuthorizations implements Client.
func (c *ClientImpl) ListHostAuthorizations(ctx context.Context, hostID uuid.UUID) ([]delegatedauthorization.HostAuthorization, error) {
	if hostID == uuid.Nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "hostID"}
	}
	raw, err := send(ctx, c.Vssps, http.MethodGet, c.hostAuthorizationURL("hostId", hostID), hostAuthorizationAPIVersion)
	if err != nil {
		return nil, err
	}
	var page struct {
		Value []delegatedauthorization.HostAuthorization `json:"value"`
	}
	if len(raw) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("decoding the host authorizations: %w", err)
	}
	return page.Value, nil
}

func (c *ClientImpl) hostAuthorizationURL(param string, id uuid.UUID) string {
	return c.VsspsURL + hostAuthorizationPath + "?" + url.Values{param: {id.String()}}.Encode()
}

// send issues one request and returns the response body with any byte order
// mark and surrounding space removed.
func send(ctx context.Context, client azuredevops.Client, method, target, apiVersion string) ([]byte, error) {
	req, err := client.CreateRequestMessage(ctx, method, target, apiVersion, nil, "", jsonMediaType, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the response: %w", err)
	}
	return bytes.TrimSpace(bytes.TrimPrefix(raw, []byte(byteOrderMark))), nil
}
