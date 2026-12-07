// Package oauthconfigurationlist is a minimal client for listing the OAuth
// configurations of the service endpoint area
// (GET _apis/serviceendpoint/oauthconfiguration), which the vendored
// serviceendpoint SDK has no method for.
package oauthconfigurationlist

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

const (
	locationID = "702edb4e-3952-43fe-a4eb-288938f3ba35"
	apiVersion = "7.1-preview.1"
)

// Client lists the OAuth configurations of the organisation.
type Client interface {
	// ListOAuthConfigurations returns the configurations, optionally only
	// those of one endpoint type and those the caller may perform the action
	// on ("manage" or "use"). Empty filters are not sent.
	ListOAuthConfigurations(ctx context.Context, endpointType, actionFilter string) ([]serviceendpoint.OAuthConfiguration, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the connection's base URL.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// ListOAuthConfigurations implements Client.
func (c *ClientImpl) ListOAuthConfigurations(ctx context.Context, endpointType, actionFilter string) ([]serviceendpoint.OAuthConfiguration, error) {
	query := url.Values{}
	if endpointType != "" {
		query.Set("endpointType", endpointType)
	}
	if actionFilter != "" {
		query.Set("actionFilter", actionFilter)
	}
	loc := uuid.MustParse(locationID)
	resp, err := c.Client.Send(ctx, http.MethodGet, loc, apiVersion, nil, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var configurations []serviceendpoint.OAuthConfiguration
	if err := c.Client.UnmarshalCollectionBody(resp, &configurations); err != nil {
		return nil, err
	}
	return configurations, nil
}
