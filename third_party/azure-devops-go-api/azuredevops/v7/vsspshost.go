package azuredevops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Helpers for the routes served on the organisation's vssps host
// (_apis/DelegatedAuth, _apis/Organization, _apis/TenantPolicy, ...). They send
// to an explicit URL instead of resolving the route through the location
// service first: that lookup is an OPTIONS call to the host which can be
// answered 401 for a personal access token scoped to one organisation.

const (
	servicesHost       = "https://dev.azure.com/"
	servicesVsspsHost  = "https://vssps.dev.azure.com/"
	legacyHostSuffix   = ".visualstudio.com"
	legacyVsspsSuffix  = ".vssps.visualstudio.com"
	httpsScheme        = "https://"
	jsonMediaType      = "application/json"
	byteOrderMarkBytes = "\xef\xbb\xbf"
)

// VsspsBaseUrl returns the vssps base URL of the organisation an organisation
// URL names (https://dev.azure.com/org gives https://vssps.dev.azure.com/org).
// A URL that is not an Azure DevOps Services address is returned unchanged,
// without a trailing slash.
func VsspsBaseUrl(organizationUrl string) string {
	trimmed := strings.TrimRight(organizationUrl, "/")
	lowered := strings.ToLower(trimmed)
	if rest, ok := strings.CutPrefix(lowered, servicesHost); ok {
		organization, _, _ := strings.Cut(rest, "/")
		return servicesVsspsHost + organization
	}
	if rest, ok := strings.CutPrefix(lowered, httpsScheme); ok {
		host, _, _ := strings.Cut(rest, "/")
		if organization, found := strings.CutSuffix(host, legacyHostSuffix); found && !strings.Contains(organization, ".") {
			return httpsScheme + organization + legacyVsspsSuffix
		}
	}
	return trimmed
}

// GetVsspsClient returns a client bound to the vssps host of the connection's
// organisation, together with that host's base URL.
func (connection *Connection) GetVsspsClient() (*Client, string) {
	baseUrl := VsspsBaseUrl(connection.BaseUrl)
	return connection.GetClientByUrl(baseUrl), baseUrl
}

// SendJson sends one request to an explicit URL and returns the response body
// with any byte order mark and surrounding space removed. A body that is not
// nil is sent as JSON. A status outside 2xx is returned as the error the
// client unwraps from the response (a WrappedError carrying the status code).
func (client *Client) SendJson(ctx context.Context, method, fullUrl, apiVersion string, body interface{}) ([]byte, error) {
	var reader io.Reader
	mediaType := ""
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encoding the request body: %w", err)
		}
		reader = bytes.NewReader(payload)
		mediaType = jsonMediaType
	}
	raw, err := client.SendRaw(ctx, method, fullUrl, apiVersion, reader, mediaType, jsonMediaType)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSpace(bytes.TrimPrefix(raw, []byte(byteOrderMarkBytes))), nil
}

// SendRaw is SendJson for a body that is already encoded, and it returns the
// response body untouched (an image keeps its first and last bytes): reader may
// be nil, mediaType is the Content-Type of the body and accept the Accept media
// type.
func (client *Client) SendRaw(ctx context.Context, method, fullUrl, apiVersion string, reader io.Reader, mediaType, accept string) ([]byte, error) {
	request, err := client.CreateRequestMessage(ctx, method, fullUrl, apiVersion, reader, mediaType, accept, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.SendRequest(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close() //nolint:errcheck
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the response of %s %s: %w", method, request.URL.Path, err)
	}
	return raw, nil
}

// IsNotFound reports whether err is a service answer with status 404.
func IsNotFound(err error) bool {
	return StatusCodeOf(err) == http.StatusNotFound
}

// StatusCodeOf returns the HTTP status code a service error carries, or 0 when
// err is not a service error.
func StatusCodeOf(err error) int {
	var value WrappedError
	if errors.As(err, &value) && value.StatusCode != nil {
		return *value.StatusCode
	}
	var pointer *WrappedError
	if errors.As(err, &pointer) && pointer != nil && pointer.StatusCode != nil {
		return *pointer.StatusCode
	}
	return 0
}
