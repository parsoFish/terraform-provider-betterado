package organization

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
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

type Client interface {
	GetOrganization(ctx context.Context, organizationName string) (*Organization, error)
}

type ClientImpl struct {
	Client azuredevops.Client
	// BaseURL is the scheme and host the organization routes are served from.
	BaseURL string
	// baseURLErr is the reason BaseURL could not be derived from the connection.
	baseURLErr error
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	baseURL, err := organizationVsspsBaseURL(connection.BaseUrl)
	return &ClientImpl{
		Client:     *client,
		BaseURL:    baseURL,
		baseURLErr: err,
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

func (c ClientImpl) GetOrganization(ctx context.Context, organizationName string) (*Organization, error) {
	if c.baseURLErr != nil {
		return nil, c.baseURLErr
	}
	if strings.TrimSpace(organizationName) == "" {
		return nil, fmt.Errorf("organization name must not be empty")
	}
	fullURL := fmt.Sprintf("%s/%s/%s", c.BaseURL, url.PathEscape(organizationName), collectionsMePath)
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
