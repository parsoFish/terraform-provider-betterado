// Package projecthistory is a minimal client for the project history route
// (GET _apis/projecthistory?minRevision=), which the vendored core SDK has the
// model for (ProjectInfo) but no client method.
package projecthistory

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
)

const (
	locationID = "6488a877-4749-4954-82ea-7340d36be9f2"
	apiVersion = "7.1-preview.2"
)

// Client reads the revision history of the organisation's projects.
type Client interface {
	// GetProjectHistory returns the project revisions at or after minRevision;
	// a nil minRevision returns the whole history (thousands of rows on a busy organisation).
	GetProjectHistory(ctx context.Context, minRevision *int64) ([]core.ProjectInfo, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

func (c *ClientImpl) GetProjectHistory(ctx context.Context, minRevision *int64) ([]core.ProjectInfo, error) {
	query := url.Values{}
	if minRevision != nil {
		query.Add("minRevision", strconv.FormatInt(*minRevision, 10))
	}
	resp, err := c.Client.Send(ctx, http.MethodGet, uuid.MustParse(locationID), apiVersion, nil, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var history []core.ProjectInfo
	if err := c.Client.UnmarshalCollectionBody(resp, &history); err != nil {
		return nil, fmt.Errorf("decoding project history: %w", err)
	}
	return history, nil
}
