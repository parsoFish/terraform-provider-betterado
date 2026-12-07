// Package oauthconfiguration is a small client for the organisation-level
// service endpoint OAuth configuration routes
// (_apis/serviceendpoint/oauthconfiguration). The vendored SDK carries the
// models for them but no client methods, and the routes are preview-only, so
// the api-version is pinned here.
package oauthconfiguration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

const (
	// apiVersion is the preview version the service serves these routes under;
	// a plain 7.1 is refused ("under preview").
	apiVersion = "7.1-preview.1"
	// locationIDString is the resource location of the oauthconfiguration area.
	locationIDString = "702edb4e-3952-43fe-a4eb-288938f3ba35"
)

var locationID = uuid.MustParse(locationIDString)

// Client reads and writes service endpoint OAuth configurations.
type Client interface {
	CreateOAuthConfiguration(ctx context.Context, args CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
	DeleteOAuthConfiguration(ctx context.Context, args DeleteOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
	GetOAuthConfiguration(ctx context.Context, args GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
	ListOAuthConfigurations(ctx context.Context, args ListOAuthConfigurationsArgs) (*[]serviceendpoint.OAuthConfiguration, error)
	UpdateOAuthConfiguration(ctx context.Context, args UpdateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient builds a Client on the organisation's base URL. The routes are
// organisation-level, so no resource-area discovery is needed.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// CreateOAuthConfigurationArgs are the arguments of CreateOAuthConfiguration.
type CreateOAuthConfigurationArgs struct {
	// (required) The configuration to create.
	ConfigurationParams *serviceendpoint.OAuthConfigurationParams
}

// CreateOAuthConfiguration creates an OAuth configuration.
func (client *ClientImpl) CreateOAuthConfiguration(ctx context.Context, args CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	if args.ConfigurationParams == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ConfigurationParams"}
	}
	body, err := json.Marshal(args.ConfigurationParams)
	if err != nil {
		return nil, err
	}
	resp, err := client.Client.Send(ctx, http.MethodPost, locationID, apiVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue serviceendpoint.OAuthConfiguration
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// DeleteOAuthConfigurationArgs are the arguments of DeleteOAuthConfiguration.
type DeleteOAuthConfigurationArgs struct {
	// (required) The configuration to delete.
	ConfigurationId *uuid.UUID
}

// DeleteOAuthConfiguration deletes an OAuth configuration and returns the
// deleted object.
func (client *ClientImpl) DeleteOAuthConfiguration(ctx context.Context, args DeleteOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	if args.ConfigurationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ConfigurationId"}
	}
	routeValues := map[string]string{"configurationId": args.ConfigurationId.String()}
	resp, err := client.Client.Send(ctx, http.MethodDelete, locationID, apiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue serviceendpoint.OAuthConfiguration
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// GetOAuthConfigurationArgs are the arguments of GetOAuthConfiguration.
type GetOAuthConfigurationArgs struct {
	// (required) The configuration to read.
	ConfigurationId *uuid.UUID
}

// GetOAuthConfiguration reads one OAuth configuration. A missing configuration
// is reported as an azuredevops.WrappedError with a 404 status.
func (client *ClientImpl) GetOAuthConfiguration(ctx context.Context, args GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	if args.ConfigurationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ConfigurationId"}
	}
	routeValues := map[string]string{"configurationId": args.ConfigurationId.String()}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue serviceendpoint.OAuthConfiguration
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// ListOAuthConfigurationsArgs are the arguments of ListOAuthConfigurations.
type ListOAuthConfigurationsArgs struct {
	// (optional) Only configurations of this endpoint type.
	EndpointType *string
	// (optional) Only configurations the caller may do this with.
	ActionFilter *serviceendpoint.OAuthConfigurationActionFilter
}

// ListOAuthConfigurations lists the organisation's OAuth configurations.
func (client *ClientImpl) ListOAuthConfigurations(ctx context.Context, args ListOAuthConfigurationsArgs) (*[]serviceendpoint.OAuthConfiguration, error) {
	queryParams := url.Values{}
	if args.EndpointType != nil {
		queryParams.Add("endpointType", *args.EndpointType)
	}
	if args.ActionFilter != nil {
		queryParams.Add("actionFilter", string(*args.ActionFilter))
	}
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, apiVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []serviceendpoint.OAuthConfiguration
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// UpdateOAuthConfigurationArgs are the arguments of UpdateOAuthConfiguration.
type UpdateOAuthConfigurationArgs struct {
	// (required) The new values.
	ConfigurationParams *serviceendpoint.OAuthConfigurationParams
	// (required) The configuration to update.
	ConfigurationId *uuid.UUID
}

// UpdateOAuthConfiguration updates an OAuth configuration.
func (client *ClientImpl) UpdateOAuthConfiguration(ctx context.Context, args UpdateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	if args.ConfigurationParams == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ConfigurationParams"}
	}
	if args.ConfigurationId == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ConfigurationId"}
	}
	body, err := json.Marshal(args.ConfigurationParams)
	if err != nil {
		return nil, err
	}
	routeValues := map[string]string{"configurationId": args.ConfigurationId.String()}
	resp, err := client.Client.Send(ctx, http.MethodPut, locationID, apiVersion, routeValues, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue serviceendpoint.OAuthConfiguration
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}
