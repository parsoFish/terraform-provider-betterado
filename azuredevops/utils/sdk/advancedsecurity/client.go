// Package advancedsecurity is a minimal client for the Advanced Security
// enablement routes (management area, host advsec.dev.azure.com), which the
// vendored SDK has no package for. The routes are served at api-version
// 7.2-preview.3; earlier versions answer with the older single-switch shape.
package advancedsecurity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// APIVersion is the api-version the enablement routes are called with.
	APIVersion = "7.2-preview.3"

	orgEnablementLocationID     = "d0c0450f-8882-46f4-a5a8-e48fea3095b0"
	projectEnablementLocationID = "6b9a4b47-5f2d-40f3-8286-b0152079074d"
	repoEnablementLocationID    = "d11a1c2b-b904-43dc-b970-bf42486262db"

	mediaTypeJSON = "application/json"
)

// Client reads and writes Advanced Security enablement.
type Client interface {
	// GetOrganizationEnablement reads the organisation defaults and the status of every repository.
	GetOrganizationEnablement(ctx context.Context) (*ScopeEnablement, error)
	// UpdateOrganizationEnablement writes the organisation's on-create defaults.
	UpdateOrganizationEnablement(ctx context.Context, update ScopeEnablementUpdate) error
	// GetProjectEnablement reads one project's defaults and the status of its repositories.
	GetProjectEnablement(ctx context.Context, project string) (*ScopeEnablement, error)
	// UpdateProjectEnablement writes one project's on-create defaults.
	UpdateProjectEnablement(ctx context.Context, project string, update ScopeEnablementUpdate) error
	// GetRepositoryEnablement reads one repository's enablement.
	GetRepositoryEnablement(ctx context.Context, project, repository string) (*RepoEnablement, error)
	// UpdateRepositoryEnablement writes the fields set in update; nil fields stay as they are.
	UpdateRepositoryEnablement(ctx context.Context, project, repository string, update RepoEnablement) error
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on a connection bound to the advsec host of the organisation.
func NewClient(connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// UnavailableClient answers every call with Err. It stands in where the
// organisation has no Advanced Security host (Azure DevOps Server).
type UnavailableClient struct{ Err error }

var errUnavailable = errors.New("Advanced Security is not available")

func (u UnavailableClient) err() error {
	if u.Err != nil {
		return u.Err
	}
	return errUnavailable
}

// GetOrganizationEnablement implements Client.
func (u UnavailableClient) GetOrganizationEnablement(context.Context) (*ScopeEnablement, error) {
	return nil, u.err()
}

// UpdateOrganizationEnablement implements Client.
func (u UnavailableClient) UpdateOrganizationEnablement(context.Context, ScopeEnablementUpdate) error {
	return u.err()
}

// GetProjectEnablement implements Client.
func (u UnavailableClient) GetProjectEnablement(context.Context, string) (*ScopeEnablement, error) {
	return nil, u.err()
}

// UpdateProjectEnablement implements Client.
func (u UnavailableClient) UpdateProjectEnablement(context.Context, string, ScopeEnablementUpdate) error {
	return u.err()
}

// GetRepositoryEnablement implements Client.
func (u UnavailableClient) GetRepositoryEnablement(context.Context, string, string) (*RepoEnablement, error) {
	return nil, u.err()
}

// UpdateRepositoryEnablement implements Client.
func (u UnavailableClient) UpdateRepositoryEnablement(context.Context, string, string, RepoEnablement) error {
	return u.err()
}

func requireSegment(name, value string) error {
	if strings.TrimSpace(value) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: name}
	}
	return nil
}

func (c *ClientImpl) get(ctx context.Context, locationID string, route map[string]string, out any) error {
	loc, err := uuid.Parse(locationID)
	if err != nil {
		return err
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, APIVersion, route, nil, nil, "", mediaTypeJSON, nil)
	if err != nil {
		return err
	}
	return c.Client.UnmarshalBody(resp, out)
}

func (c *ClientImpl) patch(ctx context.Context, locationID string, route map[string]string, body any) error {
	loc, err := uuid.Parse(locationID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encoding the enablement update: %w", err)
	}
	resp, err := c.Client.Send(ctx, http.MethodPatch, loc, APIVersion, route, nil, bytes.NewReader(payload), mediaTypeJSON, mediaTypeJSON, nil)
	if err != nil {
		return err
	}
	// The response body is not used: callers read the state back with a GET.
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return nil
}

// GetOrganizationEnablement implements Client.
func (c *ClientImpl) GetOrganizationEnablement(ctx context.Context) (*ScopeEnablement, error) {
	var out ScopeEnablement
	if err := c.get(ctx, orgEnablementLocationID, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateOrganizationEnablement implements Client.
func (c *ClientImpl) UpdateOrganizationEnablement(ctx context.Context, update ScopeEnablementUpdate) error {
	return c.patch(ctx, orgEnablementLocationID, nil, update)
}

// GetProjectEnablement implements Client.
func (c *ClientImpl) GetProjectEnablement(ctx context.Context, project string) (*ScopeEnablement, error) {
	if err := requireSegment("project", project); err != nil {
		return nil, err
	}
	var out ScopeEnablement
	if err := c.get(ctx, projectEnablementLocationID, map[string]string{"project": project}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateProjectEnablement implements Client.
func (c *ClientImpl) UpdateProjectEnablement(ctx context.Context, project string, update ScopeEnablementUpdate) error {
	if err := requireSegment("project", project); err != nil {
		return err
	}
	return c.patch(ctx, projectEnablementLocationID, map[string]string{"project": project}, update)
}

// GetRepositoryEnablement implements Client.
func (c *ClientImpl) GetRepositoryEnablement(ctx context.Context, project, repository string) (*RepoEnablement, error) {
	if err := requireSegment("project", project); err != nil {
		return nil, err
	}
	if err := requireSegment("repository", repository); err != nil {
		return nil, err
	}
	var out RepoEnablement
	if err := c.get(ctx, repoEnablementLocationID, map[string]string{"project": project, "repository": repository}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateRepositoryEnablement implements Client.
func (c *ClientImpl) UpdateRepositoryEnablement(ctx context.Context, project, repository string, update RepoEnablement) error {
	if err := requireSegment("project", project); err != nil {
		return err
	}
	if err := requireSegment("repository", repository); err != nil {
		return err
	}
	return c.patch(ctx, repoEnablementLocationID, map[string]string{"project": project, "repository": repository}, update)
}
