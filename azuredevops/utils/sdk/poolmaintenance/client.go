// Package poolmaintenance is a minimal client for the agent pool maintenance
// definition routes (_apis/distributedtask/pools/{poolId}/maintenancedefinitions),
// which the vendored taskagent SDK has the model for but no method.
package poolmaintenance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// ErrNotFound is returned by GetMaintenanceDefinition when the service has no
// such definition.
var ErrNotFound = errors.New("maintenance definition not found")

const (
	locationID = "80572e16-58f0-4419-ac07-d19fde32195c"
	apiVersion = "7.1-preview.1"
)

// Client creates, reads, updates and deletes the maintenance definitions of an
// agent pool.
type Client interface {
	// ListMaintenanceDefinitions returns every definition of the pool.
	ListMaintenanceDefinitions(ctx context.Context, poolID int) ([]Definition, error)
	// GetMaintenanceDefinition returns one definition; a missing one is an
	// error for which IsNotFound is true.
	GetMaintenanceDefinition(ctx context.Context, poolID, definitionID int) (*Definition, error)
	// AddMaintenanceDefinition creates a definition and returns it as stored.
	AddMaintenanceDefinition(ctx context.Context, poolID int, definition *Definition) (*Definition, error)
	// UpdateMaintenanceDefinition replaces a definition and returns it as stored.
	UpdateMaintenanceDefinition(ctx context.Context, poolID, definitionID int, definition *Definition) (*Definition, error)
	// DeleteMaintenanceDefinition removes a definition.
	DeleteMaintenanceDefinition(ctx context.Context, poolID, definitionID int) error
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func routeValues(poolID int, definitionID *int) map[string]string {
	values := map[string]string{"poolId": strconv.Itoa(poolID)}
	if definitionID != nil {
		values["definitionId"] = strconv.Itoa(*definitionID)
	}
	return values
}

func (c *ClientImpl) ListMaintenanceDefinitions(ctx context.Context, poolID int) ([]Definition, error) {
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, routeValues(poolID, nil), url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var definitions []Definition
	if err := c.Client.UnmarshalCollectionBody(resp, &definitions); err != nil {
		return nil, err
	}
	return definitions, nil
}

func (c *ClientImpl) GetMaintenanceDefinition(ctx context.Context, poolID, definitionID int) (*Definition, error) {
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, routeValues(poolID, &definitionID), url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var definition Definition
	if err := c.Client.UnmarshalBody(resp, &definition); err != nil {
		return nil, err
	}
	// The service answers an unknown definition id with 200 and a null body.
	if definition.Id == nil {
		return nil, fmt.Errorf("%w: definition %d of pool %d", ErrNotFound, definitionID, poolID)
	}
	return &definition, nil
}

func (c *ClientImpl) AddMaintenanceDefinition(ctx context.Context, poolID int, definition *Definition) (*Definition, error) {
	if definition == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "definition"}
	}
	body, err := json.Marshal(definition)
	if err != nil {
		return nil, err
	}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodPost, loc, apiVersion, routeValues(poolID, nil), url.Values{}, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var stored Definition
	if err := c.Client.UnmarshalBody(resp, &stored); err != nil {
		return nil, err
	}
	return &stored, nil
}

func (c *ClientImpl) UpdateMaintenanceDefinition(ctx context.Context, poolID, definitionID int, definition *Definition) (*Definition, error) {
	if definition == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "definition"}
	}
	body, err := json.Marshal(definition)
	if err != nil {
		return nil, err
	}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodPut, loc, apiVersion, routeValues(poolID, &definitionID), url.Values{}, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var stored Definition
	if err := c.Client.UnmarshalBody(resp, &stored); err != nil {
		return nil, err
	}
	return &stored, nil
}

func (c *ClientImpl) DeleteMaintenanceDefinition(ctx context.Context, poolID, definitionID int) error {
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodDelete, loc, apiVersion, routeValues(poolID, &definitionID), url.Values{}, nil, "", "application/json", nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// IsNotFound reports whether err says the definition does not exist: the
// SDK's wrapped 404 (returned by value or by pointer depending on whether the
// body was empty) or ErrNotFound.
func IsNotFound(err error) bool {
	if errors.Is(err, ErrNotFound) {
		return true
	}
	var status *int
	switch e := err.(type) {
	case azuredevops.WrappedError:
		status = e.StatusCode
	case *azuredevops.WrappedError:
		status = e.StatusCode
	}
	return status != nil && *status == http.StatusNotFound
}
