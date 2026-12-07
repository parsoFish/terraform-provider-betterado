// Package testextensionfields is a minimal client for the custom test field
// definitions of a project (the "test extension fields"):
//
//	GET    {project}/_apis/testresults/extensionfields?scopeFilter=
//	POST   {project}/_apis/testresults/extensionfields
//	DELETE {project}/_apis/testresults/extensionfields/{fieldId}
//
// served by the test results service (vstmr.dev.azure.com). The vendored SDK has
// the CustomTestFieldDefinition model but no client method for these routes.
package testextensionfields

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"
)

const apiVersion = "7.1-preview.1"

// Client manages the custom test field definitions of a project.
type Client interface {
	// List returns the field definitions visible under the scope filter ("all" lists every scope).
	List(ctx context.Context, project string, scope test.CustomTestFieldScope) ([]test.CustomTestFieldDefinition, error)
	// Create adds one field definition and returns the definition the service stored.
	Create(ctx context.Context, project string, def test.CustomTestFieldDefinition) (*test.CustomTestFieldDefinition, error)
	// Delete removes a field definition by id.
	Delete(ctx context.Context, project string, fieldID int) error
}

// ClientImpl is the HTTP implementation of Client. The test results host is
// resolved from the organisation's resource areas on first use, so building the
// provider's client costs no request.
type ClientImpl struct {
	Connection *azuredevops.Connection
	// AreaID is the resource area that serves the routes (the test results area).
	AreaID uuid.UUID

	mu      sync.Mutex
	client  *azuredevops.Client
	baseURL string
}

// NewClient builds a Client on the connection; no request is made until a method is called.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Connection: connection, AreaID: testresults.ResourceAreaId}
}

// resolve finds (once) the host serving the area.
func (c *ClientImpl) resolve(ctx context.Context) (*azuredevops.Client, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		return c.client, c.baseURL, nil
	}
	base := strings.TrimRight(c.Connection.BaseUrl, "/")
	root := c.Connection.GetClientByUrl(base)
	areas, err := root.GetResourceAreas(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("resolving the test results host: %w", err)
	}
	if areas != nil {
		for _, area := range *areas {
			if area.Id != nil && *area.Id == c.AreaID && area.LocationUrl != nil && *area.LocationUrl != "" {
				base = strings.TrimRight(*area.LocationUrl, "/")
				break
			}
		}
	}
	c.client = c.Connection.GetClientByUrl(base)
	c.baseURL = base
	return c.client, c.baseURL, nil
}

func routePath(project string, fieldID *int) (string, error) {
	if project == "" {
		return "", fmt.Errorf("project is required")
	}
	path := url.PathEscape(project) + "/_apis/testresults/extensionfields"
	if fieldID != nil {
		path += "/" + strconv.Itoa(*fieldID)
	}
	return path, nil
}

func (c *ClientImpl) do(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, error) {
	client, base, err := c.resolve(ctx)
	if err != nil {
		return nil, err
	}
	fullURL := base + "/" + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	var reader io.Reader
	mediaType := ""
	if body != nil {
		reader = bytes.NewReader(body)
		mediaType = "application/json"
	}
	req, err := client.CreateRequestMessage(ctx, method, fullURL, apiVersion, reader, mediaType, "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the test extension field response: %w", err)
	}
	return bytes.TrimPrefix(out, []byte("\xef\xbb\xbf")), nil
}

func (c *ClientImpl) List(ctx context.Context, project string, scope test.CustomTestFieldScope) ([]test.CustomTestFieldDefinition, error) {
	path, err := routePath(project, nil)
	if err != nil {
		return nil, err
	}
	body, err := c.do(ctx, http.MethodGet, path, url.Values{"scopeFilter": []string{string(scope)}}, nil)
	if err != nil {
		return nil, err
	}
	return parseDefinitions(body)
}

func (c *ClientImpl) Create(ctx context.Context, project string, def test.CustomTestFieldDefinition) (*test.CustomTestFieldDefinition, error) {
	path, err := routePath(project, nil)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal([]test.CustomTestFieldDefinition{def})
	if err != nil {
		return nil, err
	}
	body, err := c.do(ctx, http.MethodPost, path, nil, payload)
	if err != nil {
		return nil, err
	}
	created, err := parseDefinitions(body)
	if err != nil {
		return nil, err
	}
	if len(created) != 1 {
		return nil, fmt.Errorf("creating a test extension field returned %d definitions, expected 1", len(created))
	}
	return &created[0], nil
}

func (c *ClientImpl) Delete(ctx context.Context, project string, fieldID int) error {
	path, err := routePath(project, &fieldID)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodDelete, path, nil, nil)
	return err
}

// parseDefinitions reads a collection envelope ({"count":n,"value":[...]}) or a bare array.
func parseDefinitions(body []byte) ([]test.CustomTestFieldDefinition, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var defs []test.CustomTestFieldDefinition
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &defs); err != nil {
			return nil, fmt.Errorf("decoding test extension fields: %w", err)
		}
		return defs, nil
	}
	var envelope struct {
		Value []test.CustomTestFieldDefinition `json:"value"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, fmt.Errorf("decoding test extension fields: %w", err)
	}
	return envelope.Value, nil
}
