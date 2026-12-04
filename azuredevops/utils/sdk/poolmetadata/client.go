// Package poolmetadata is a minimal client for the agent pool metadata route
// (GET/PUT _apis/distributedtask/pools/{poolId}/poolmetadata), which the
// vendored taskagent SDK has no method for.
package poolmetadata

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	locationID = "0d62f887-9f53-48b9-9161-4c35d5735b0f"
	apiVersion = "7.1-preview.1"
	// The PUT route accepts only json, json-patch or octet-stream bodies.
	contentType = "application/octet-stream"
)

// Client reads and writes the free-text metadata blob of an agent pool.
type Client interface {
	// GetPoolMetadata returns the metadata of the pool. A pool that has no
	// metadata yields the empty string.
	GetPoolMetadata(ctx context.Context, poolID int) (string, error)
	// SetPoolMetadata replaces the metadata of the pool.
	SetPoolMetadata(ctx context.Context, poolID int, metadata string) error
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func routeValues(poolID int) map[string]string {
	return map[string]string{"poolId": strconv.Itoa(poolID)}
}

func (c *ClientImpl) GetPoolMetadata(ctx context.Context, poolID int) (string, error) {
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, routeValues(poolID), url.Values{}, nil, "", contentType, nil)
	if err != nil {
		if isNotFound(err) {
			return "", nil
		}
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading pool metadata response: %w", err)
	}
	return string(body), nil
}

func (c *ClientImpl) SetPoolMetadata(ctx context.Context, poolID int, metadata string) error {
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodPut, loc, apiVersion, routeValues(poolID), url.Values{}, bytes.NewReader([]byte(metadata)), contentType, "application/json", nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// isNotFound reports whether err is the SDK's wrapped 404, which the SDK
// returns by value or by pointer depending on whether the body was empty.
func isNotFound(err error) bool {
	var status *int
	switch e := err.(type) {
	case azuredevops.WrappedError:
		status = e.StatusCode
	case *azuredevops.WrappedError:
		status = e.StatusCode
	}
	return status != nil && *status == http.StatusNotFound
}
