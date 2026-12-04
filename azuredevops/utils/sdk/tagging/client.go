// Package tagging is a minimal client for the Tagging service
// (GET/POST/PATCH/DELETE _apis/Tagging/scopes/{scopeId}/tags[/{tagId}]), which
// the vendored core SDK has the models for (WebApiTagDefinition,
// WebApiCreateTagRequestData) but no client methods.
package tagging

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
)

const (
	locationID = "cf333e53-8825-4d68-8877-6eeb6bf98e2d"
	apiVersion = "7.1-preview.1"
)

// Client manages the tag definitions of one scope. A project's id is the scope
// that work item tags live in.
type Client interface {
	// ListTags returns the tag definitions of the scope; inactive ones only when includeInactive is set.
	ListTags(ctx context.Context, scopeID uuid.UUID, includeInactive bool) ([]core.WebApiTagDefinition, error)
	// GetTag returns one tag definition. A missing tag is an error for which IsNotFound is true.
	GetTag(ctx context.Context, scopeID, tagID uuid.UUID) (*core.WebApiTagDefinition, error)
	// CreateTag creates a tag definition with the given name.
	CreateTag(ctx context.Context, scopeID uuid.UUID, name string) (*core.WebApiTagDefinition, error)
	// UpdateTag renames and/or (de)activates a tag definition; a nil argument is left unchanged.
	UpdateTag(ctx context.Context, scopeID, tagID uuid.UUID, name *string, active *bool) (*core.WebApiTagDefinition, error)
	// DeleteTag deletes a tag definition.
	DeleteTag(ctx context.Context, scopeID, tagID uuid.UUID) error
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func routeValues(scopeID uuid.UUID, tagID *uuid.UUID) map[string]string {
	values := map[string]string{"scopeId": scopeID.String()}
	if tagID != nil {
		values["tagId"] = tagID.String()
	}
	return values
}

func (c *ClientImpl) ListTags(ctx context.Context, scopeID uuid.UUID, includeInactive bool) ([]core.WebApiTagDefinition, error) {
	query := url.Values{}
	if includeInactive {
		query.Add("includeInactive", "true")
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(locationID), apiVersion, routeValues(scopeID, nil), query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var tags []core.WebApiTagDefinition
	if err := c.Client.UnmarshalCollectionBody(resp, &tags); err != nil {
		return nil, fmt.Errorf("decoding tag definitions: %w", err)
	}
	return tags, nil
}

func (c *ClientImpl) GetTag(ctx context.Context, scopeID, tagID uuid.UUID) (*core.WebApiTagDefinition, error) {
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(locationID), apiVersion, routeValues(scopeID, &tagID), url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	return c.decodeTag(resp)
}

func (c *ClientImpl) CreateTag(ctx context.Context, scopeID uuid.UUID, name string) (*core.WebApiTagDefinition, error) {
	body, err := json.Marshal(core.WebApiCreateTagRequestData{Name: &name})
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodPost, uuid.MustParse(locationID), apiVersion, routeValues(scopeID, nil), url.Values{}, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	return c.decodeTag(resp)
}

func (c *ClientImpl) UpdateTag(ctx context.Context, scopeID, tagID uuid.UUID, name *string, active *bool) (*core.WebApiTagDefinition, error) {
	body, err := json.Marshal(core.WebApiTagDefinition{Name: name, Active: active})
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Send(ctx, http.MethodPatch, uuid.MustParse(locationID), apiVersion, routeValues(scopeID, &tagID), url.Values{}, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	return c.decodeTag(resp)
}

func (c *ClientImpl) DeleteTag(ctx context.Context, scopeID, tagID uuid.UUID) error {
	resp, err := c.Client.Send(ctx, http.MethodDelete, uuid.MustParse(locationID), apiVersion, routeValues(scopeID, &tagID), url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (c *ClientImpl) decodeTag(resp *http.Response) (*core.WebApiTagDefinition, error) {
	var tag core.WebApiTagDefinition
	if err := c.Client.UnmarshalBody(resp, &tag); err != nil {
		return nil, fmt.Errorf("decoding tag definition: %w", err)
	}
	return &tag, nil
}

// IsNotFound reports whether err is the SDK's wrapped 404, which the SDK
// returns by value or by pointer depending on whether the body was empty.
func IsNotFound(err error) bool {
	var status *int
	switch e := err.(type) {
	case azuredevops.WrappedError:
		status = e.StatusCode
	case *azuredevops.WrappedError:
		status = e.StatusCode
	}
	return status != nil && *status == http.StatusNotFound
}
